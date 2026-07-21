#!/usr/bin/env bash
# End-to-end kind suite: L1 public internet + L2 mock SaaS + L3 Azure-like TCP.
#
# Usage:
#   bash test/kind/e2e-real.sh
#   SKIP_L1=1 bash test/kind/e2e-real.sh          # no egress / offline
#   E2E_TIMEOUT_SEC=240 bash test/kind/e2e-real.sh
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KIND_DIR="$ROOT_DIR/test/kind"
MANIFEST="$KIND_DIR/manifests/e2e-real-deps.yaml"
CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
HTTP_BASE="${HTTP_BASE:-http://127.0.0.1:18080}"
METRICS_BASE="${METRICS_BASE:-http://127.0.0.1:19090}"
NS_E2E=e2e-real
NS_APP=external-metrics-exporter
SKIP_L1="${SKIP_L1:-0}"
E2E_TIMEOUT_SEC="${E2E_TIMEOUT_SEC:-240}"
FAST_PROBE="${FAST_PROBE:-1}"

# shellcheck source=deps.sh
source "$KIND_DIR/deps.sh"

kind_test_require kubectl curl python3
kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null

pass=0
fail=0
skip=0

ok() { echo "  PASS  $*"; pass=$((pass + 1)); }
ko() { echo "  FAIL  $*"; fail=$((fail + 1)); }
sk() { echo "  SKIP  $*"; skip=$((skip + 1)); }

ensure_port_forward() {
  if curl -fsS "${HTTP_BASE}/healthz" >/dev/null 2>&1; then
    return 0
  fi
  echo "==> starting exporter port-forward"
  pkill -f "port-forward svc/external-metrics-exporter" 2>/dev/null || true
  sleep 1
  nohup kubectl -n "$NS_APP" port-forward svc/external-metrics-exporter 18080:8080 19090:9090 \
    >/tmp/eme-pf-e2e.log 2>&1 &
  disown || true
  for _ in $(seq 1 40); do
    if curl -fsS "${HTTP_BASE}/healthz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "exporter API not reachable at ${HTTP_BASE}" >&2
  exit 1
}

speed_up_probe_interval() {
  [[ "$FAST_PROBE" == "1" ]] || return 0
  echo "==> speeding discovery/probe interval to 15s for e2e"
  local tmp
  tmp="$(mktemp)"
  kubectl -n "$NS_APP" get configmap external-metrics-exporter-config -o json >"$tmp"
  python3 - "$tmp" <<'PY'
import json, sys, re
path = sys.argv[1]
cm = json.load(open(path))
cfg = cm["data"]["config.yaml"]
cfg = re.sub(r"(?m)^(      kubernetesInterval:\s*)\S+", r"\g<1>15s", cfg)
# Only the collection.interval line (indented under collection)
cfg = re.sub(
    r"(?ms)(collection:\n(?:.*\n)*?      interval:\s*)\S+",
    r"\g<1>15s",
    cfg,
    count=1,
)
cm["data"]["config.yaml"] = cfg
json.dump(cm, open(path, "w"))
PY
  kubectl apply -f "$tmp"
  rm -f "$tmp"
  kubectl -n "$NS_APP" rollout restart deployment/external-metrics-exporter
  kubectl -n "$NS_APP" rollout status deployment/external-metrics-exporter --timeout=180s
}

echo "==> [0] apply e2e-real backends + shop-api"
kubectl apply -f "$MANIFEST"
for d in mock-payments mock-ratelimit e2e-postgres e2e-redis shop-api; do
  kubectl -n "$NS_E2E" rollout status "deployment/$d" --timeout=180s
done

echo "==> [0] patch CoreDNS for L2/L3 FQDNs"
bash "$KIND_DIR/patch-coredns-e2e.sh"

ensure_port_forward
speed_up_probe_interval
ensure_port_forward

echo "==> [0] wait for shop-api discovery"
WID=""
deadline=$((SECONDS + 120))
while (( SECONDS < deadline )); do
  payload="$(curl -fsS "${HTTP_BASE}/v1/workloads?tenantId=default")"
  WID="$(python3 -c '
import json,sys
for w in json.load(sys.stdin):
  if w.get("namespace")=="e2e-real" and w.get("name")=="shop-api":
    print(w["id"]); break
' <<<"$payload")"
  if [[ -n "$WID" ]]; then
    break
  fi
  sleep 3
done
if [[ -z "$WID" ]]; then
  echo "shop-api not discovered" >&2
  curl -fsS "${HTTP_BASE}/v1/workloads?tenantId=default" | python3 -m json.tool | head -80
  exit 1
fi
ok "shop-api discovered id=${WID}"

echo "==> [0] seed runtime DNS/flows for L2/L3 (active edges)"
POD="$(kubectl -n "$NS_E2E" get pod -l app=shop-api -o jsonpath='{.items[0].metadata.name}')"
curl -fsS -X POST "${HTTP_BASE}/v1/runtime/events" \
  -H 'Content-Type: application/json' \
  -d "$(cat <<EOF
{
  "dns": [
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"api.github.com","ips":["140.82.121.6"]},
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"httpbin.org","ips":["54.243.0.1"]},
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"api.mock-payments.example","ips":["$(kubectl -n "$NS_E2E" get svc mock-payments -o jsonpath='{.spec.clusterIP}')"]},
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"api.mock-ratelimit.example","ips":["$(kubectl -n "$NS_E2E" get svc mock-ratelimit -o jsonpath='{.spec.clusterIP}')"]},
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"e2e-pg.postgres.database.azure.com","ips":["$(kubectl -n "$NS_E2E" get svc e2e-postgres -o jsonpath='{.spec.clusterIP}')"]},
    {"namespace":"${NS_E2E}","pod":"${POD}","hostname":"e2e-cache.redis.cache.windows.net","ips":["$(kubectl -n "$NS_E2E" get svc e2e-redis -o jsonpath='{.spec.clusterIP}')"]}
  ],
  "flows": [
    {"namespace":"${NS_E2E}","pod":"${POD}","dstIp":"$(kubectl -n "$NS_E2E" get svc mock-payments -o jsonpath='{.spec.clusterIP}')","dstPort":80,"protocol":"tcp"},
    {"namespace":"${NS_E2E}","pod":"${POD}","dstIp":"$(kubectl -n "$NS_E2E" get svc e2e-postgres -o jsonpath='{.spec.clusterIP}')","dstPort":5432,"protocol":"tcp"},
    {"namespace":"${NS_E2E}","pod":"${POD}","dstIp":"$(kubectl -n "$NS_E2E" get svc e2e-redis -o jsonpath='{.spec.clusterIP}')","dstPort":6379,"protocol":"tcp"}
  ]
}
EOF
)" >/dev/null
ok "runtime evidence posted for ${POD}"

echo "==> [0] wait for declared deps + probe metrics (timeout ${E2E_TIMEOUT_SEC}s)"
python3 - "$HTTP_BASE" "$METRICS_BASE" "$WID" "$SKIP_L1" "$E2E_TIMEOUT_SEC" <<'PY'
import json, re, sys, time, urllib.request

http_base, metrics_base, wid, skip_l1, timeout = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4] == "1", int(sys.argv[5])

def get_json(url):
    with urllib.request.urlopen(url, timeout=15) as r:
        return json.load(r)

def metrics_text():
    with urllib.request.urlopen(metrics_base + "/metrics", timeout=15) as r:
        return r.read().decode()

def has_series(text, metric, resource_id, workload="shop-api"):
    # Match labels loosely.
    for line in text.splitlines():
        if not line.startswith(metric + "{"):
            continue
        if f'resource_id="{resource_id}"' in line and f'workload="{workload}"' in line:
            return True
    return False

def latency_ok(text, resource_id):
    for line in text.splitlines():
        if not line.startswith("omnivya_dependency_latency_seconds{"):
            continue
        if f'resource_id="{resource_id}"' in line and 'workload="shop-api"' in line:
            m = re.search(r"\}\s+([0-9.eE+-]+)\s*$", line)
            if m and float(m.group(1)) > 0:
                return True
    return False

def errors_zeroish(text, resource_id):
    for line in text.splitlines():
        if not line.startswith("omnivya_dependency_errors_total{"):
            continue
        if f'resource_id="{resource_id}"' in line and 'workload="shop-api"' in line:
            m = re.search(r"\}\s+([0-9.eE+-]+)\s*$", line)
            if m:
                return float(m.group(1)) == 0.0
    return False

def quota_present(text, host_hint="api.mock-ratelimit.example"):
    # quota metric uses scope labels, not resource_id always — accept any quota_remaining after ratelimit probe
    return "omnivya_dependency_quota_remaining_ratio{" in text

checks = {
    "L2.discovery.payments": lambda deps, text: any(
        (d.get("target") or {}).get("hostname") == "api.mock-payments.example"
        or (d.get("dependency") or {}).get("resourceId", "").endswith("api.mock-payments.example")
        or "api.mock-payments.example" in json.dumps(d)
        for d in deps
    ),
    "L2.discovery.ratelimit": lambda deps, text: "api.mock-ratelimit.example" in json.dumps(deps),
    "L3.discovery.postgres": lambda deps, text: "e2e-pg.postgres.database.azure.com" in json.dumps(deps),
    "L3.discovery.redis": lambda deps, text: "e2e-cache.redis.cache.windows.net" in json.dumps(deps),
    "L2.probe.payments": lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "api.mock-payments.example")
        and latency_ok(text, "api.mock-payments.example")
        and errors_zeroish(text, "api.mock-payments.example"),
    "L2.probe.ratelimit": lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "api.mock-ratelimit.example")
        and errors_zeroish(text, "api.mock-ratelimit.example"),
    "L2.quota.ratelimit": lambda deps, text: quota_present(text),
    "L3.probe.postgres": lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "e2e-pg.postgres.database.azure.com")
        and errors_zeroish(text, "e2e-pg.postgres.database.azure.com"),
    "L3.probe.redis": lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "e2e-cache.redis.cache.windows.net")
        and errors_zeroish(text, "e2e-cache.redis.cache.windows.net"),
}

if not skip_l1:
    checks["L1.discovery.github"] = lambda deps, text: "api.github.com" in json.dumps(deps)
    checks["L1.discovery.httpbin"] = lambda deps, text: "httpbin.org" in json.dumps(deps)
    checks["L1.probe.github"] = lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "api.github.com") and latency_ok(text, "api.github.com")
    checks["L1.probe.httpbin"] = lambda deps, text: has_series(text, "omnivya_dependency_requests_total", "httpbin.org") and (
        errors_zeroish(text, "httpbin.org") or has_series(text, "omnivya_dependency_latency_seconds", "httpbin.org")
    )

pending = set(checks)
deadline = time.time() + timeout
last_deps, last_text = [], ""
while pending and time.time() < deadline:
    try:
        last_deps = get_json(f"{http_base}/v1/workloads/{wid}/dependencies")
        last_text = metrics_text()
    except Exception as e:
        print(f"  wait: fetch error {e}", flush=True)
        time.sleep(5)
        continue
    done = []
    for name in list(pending):
        try:
            if checks[name](last_deps, last_text):
                print(f"  PASS  {name}", flush=True)
                done.append(name)
        except Exception:
            pass
    for name in done:
        pending.discard(name)
    if pending:
        time.sleep(5)

# Print remaining
for name in sorted(pending):
    print(f"  FAIL  {name}", flush=True)

# Summary counts for bash
print(f"__RESULT__ pass={len(checks)-len(pending)} fail={len(pending)} skip_l1={int(skip_l1)}")
if pending:
    # helpful dump
    hosts = []
    for d in last_deps:
        blob = json.dumps(d)
        for h in ["api.github.com", "httpbin.org", "api.mock-payments.example", "api.mock-ratelimit.example",
                  "e2e-pg.postgres.database.azure.com", "e2e-cache.redis.cache.windows.net"]:
            if h in blob:
                hosts.append(h)
    print("discovered hosts:", sorted(set(hosts)), flush=True)
    for h in ["api.mock-payments.example", "api.mock-ratelimit.example",
              "e2e-pg.postgres.database.azure.com", "e2e-cache.redis.cache.windows.net",
              "api.github.com", "httpbin.org"]:
        lines = [ln for ln in last_text.splitlines() if h in ln and ln.startswith("omnivya_dependency_")]
        print(f"--- metrics for {h} ({len(lines)}) ---", flush=True)
        for ln in lines[:8]:
            print(ln, flush=True)
    sys.exit(1)
PY

# Capture python result line isn't needed — script exits 1 on fail.
# Recount for local ok/ko from the output already printed by python.
# Re-run a quick L1 egress advisory if skipped.
if [[ "$SKIP_L1" == "1" ]]; then
  sk "L1 public internet checks (SKIP_L1=1)"
fi

echo
echo "==> e2e-real complete"
echo "    Grafana: http://127.0.0.1:13000/d/eme-observer"
echo "    Filter namespace=e2e-real workload=shop-api"
echo "    Tear down: kubectl delete ns e2e-real"
echo "    (CoreDNS hosts block remains until next patch-coredns-e2e.sh / cluster recreate)"
