#!/usr/bin/env bash
# Stress the exporter with synthetic passive RED + rate-limit samples so Grafana
# shows moving Golden / RED / USE series (kind demo only — no secrets).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KIND_DIR="$ROOT_DIR/test/kind"
# shellcheck source=deps.sh
source "$KIND_DIR/deps.sh"

HTTP_BASE="${HTTP_BASE:-http://127.0.0.1:18080}"
DURATION_SEC="${DURATION_SEC:-180}"
INTERVAL_SEC="${INTERVAL_SEC:-5}"
NS="${NS:-demo-apps}"

kind_test_require curl python3

if ! curl -fsS "${HTTP_BASE}/v1/health" >/dev/null; then
  echo "exporter not reachable at ${HTTP_BASE} — run: bash test/kind/port-forward.sh" >&2
  exit 1
fi

POD="$(kubectl -n "$NS" get pod -l app=checkout-api -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
WORKER_POD="$(kubectl -n "$NS" get pod -l app=cache-worker -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"

echo "==> stress start: duration=${DURATION_SEC}s interval=${INTERVAL_SEC}s → ${HTTP_BASE}"
echo "    hosts: api.stripe.com api.github.com api.vendor.example"
[[ -n "$POD" ]] && echo "    runtime pod: ${POD}"

end=$((SECONDS + DURATION_SEC))
tick=0
posted=0

while (( SECONDS < end )); do
  tick=$((tick + 1))
  # Wave + spike so series move on the dashboard.
  phase=$(python3 -c "import math; print(math.sin(${tick}/3.0))")
  burst=$(python3 -c "print(1.0 if ${tick} % 7 == 0 else 0.0)")

  python3 - "$HTTP_BASE" "$tick" "$phase" "$burst" "$NS" "$POD" "$WORKER_POD" <<'PY'
import json, math, os, sys, urllib.request

base, tick, phase, burst = sys.argv[1], int(sys.argv[2]), float(sys.argv[3]), float(sys.argv[4])
ns, pod, worker = sys.argv[5], sys.argv[6], sys.argv[7]

def post(path, body):
    data = json.dumps(body).encode()
    req = urllib.request.Request(
        base + path, data=data, method="POST",
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(req, timeout=10) as r:
        r.read()

# Scenario profiles: healthy SaaS, flaky vendor, GitHub with latency spikes.
profiles = [
    {
        "hostname": "api.stripe.com",
        "req": 180 + 80 * phase + 120 * burst,
        "err_rate": 0.01 + 0.04 * max(0, -phase) + 0.12 * burst,
        "lat": 0.025 + 0.02 * abs(phase) + 0.08 * burst,
        "limit": 1000,
        "remaining_base": 0.85,
    },
    {
        "hostname": "api.github.com",
        "req": 90 + 40 * phase,
        "err_rate": 0.02 + 0.06 * (1 if tick % 11 == 0 else 0),
        "lat": 0.08 + 0.12 * abs(phase) + (0.4 if tick % 11 == 0 else 0),
        "limit": 5000,
        "remaining_base": 0.92,
    },
    {
        "hostname": "api.vendor.example",
        "req": 40 + 30 * phase + 60 * burst,
        "err_rate": 0.05 + 0.25 * max(0, phase) + 0.35 * burst,
        "lat": 0.05 + 0.15 * abs(phase) + 0.3 * burst,
        "limit": 200,
        "remaining_base": 0.55,
    },
]

for p in profiles:
    reqs = max(1.0, p["req"])
    errs = max(0.0, min(reqs, reqs * p["err_rate"]))
    post("/v1/providers/passive-red", {
        "hostname": p["hostname"],
        "requests": round(reqs, 1),
        "errors": round(errs, 1),
        "durationSeconds": round(max(0.001, p["lat"]), 4),
        "hasLatency": True,
    })
    # Quota headroom drains slowly, then recovers — USE saturation story.
    drain = 0.35 * (0.5 + 0.5 * math.sin(tick / 8.0))
    rem = max(5, int(p["limit"] * (p["remaining_base"] - drain)))
    post("/v1/providers/rate-limit", {
        "hostname": p["hostname"],
        "headers": {
            "X-RateLimit-Limit": str(p["limit"]),
            "X-RateLimit-Remaining": str(rem),
            "X-RateLimit-Reset": "1700000000",
        },
    })

# Keep runtime evidence warm (active edges).
if pod:
    dns = [
        {"namespace": ns, "pod": pod, "hostname": "api.stripe.com", "ips": ["10.0.30.1"]},
        {"namespace": ns, "pod": pod, "hostname": "api.github.com", "ips": ["10.0.30.2"]},
        {"namespace": ns, "pod": pod, "hostname": "api.vendor.example", "ips": ["10.0.30.3"]},
        {"namespace": ns, "pod": pod, "hostname": "demo-pg.postgres.database.azure.com", "ips": ["10.0.20.5"]},
        {"namespace": ns, "pod": pod, "hostname": "demo-cache.redis.cache.windows.net", "ips": ["10.0.20.6"]},
    ]
    flows = [
        {"namespace": ns, "pod": pod, "dstIp": "10.0.30.1", "dstPort": 443, "protocol": "tcp"},
        {"namespace": ns, "pod": pod, "dstIp": "10.0.30.2", "dstPort": 443, "protocol": "tcp"},
        {"namespace": ns, "pod": pod, "dstIp": "10.0.30.3", "dstPort": 443, "protocol": "tcp"},
    ]
    if worker:
        dns.append({"namespace": ns, "pod": worker, "hostname": "demo-cache.redis.cache.windows.net", "ips": ["10.0.20.6"]})
        flows.append({"namespace": ns, "pod": worker, "dstIp": "10.0.20.6", "dstPort": 6380, "protocol": "tcp"})
    post("/v1/runtime/events", {"dns": dns, "flows": flows})

print(f"tick={tick} phase={phase:+.2f} burst={int(burst)} ok", flush=True)
PY
  posted=$((posted + 1))
  sleep "$INTERVAL_SEC"
done

echo "==> stress done: ${posted} ticks"
echo "    Grafana: http://127.0.0.1:13000/d/eme-observer"
curl -fsS -G 'http://127.0.0.1:18428/api/v1/query' \
  --data-urlencode 'query=count(omnivya_dependency_requests_total)' 2>/dev/null \
  | python3 -c 'import sys,json; r=json.load(sys.stdin); print("dependency request series:", r["data"]["result"][0]["value"][1] if r["data"]["result"] else 0)' \
  || true
