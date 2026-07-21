#!/usr/bin/env bash
# Deploy demo-apps fixtures and exercise declared + runtime + provider use cases.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KIND_DIR="$ROOT_DIR/test/kind"
MANIFEST="$KIND_DIR/manifests/demo-apps.yaml"
CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
HTTP_BASE="${HTTP_BASE:-http://127.0.0.1:18080}"
METRICS_BASE="${METRICS_BASE:-http://127.0.0.1:19090}"
NS=demo-apps

# shellcheck source=deps.sh
source "$KIND_DIR/deps.sh"

kind_test_require kubectl curl
kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null

echo "==> applying demo-apps fixtures"
kubectl apply -f "$MANIFEST"
kubectl -n "$NS" rollout status deployment/checkout-api --timeout=120s
kubectl -n "$NS" rollout status deployment/cache-worker --timeout=120s

ensure_port_forward() {
  if curl -fsS "${HTTP_BASE}/healthz" >/dev/null 2>&1; then
    return 0
  fi
  echo "==> starting exporter port-forward"
  pkill -f "port-forward svc/external-metrics-exporter" 2>/dev/null || true
  sleep 1
  nohup kubectl -n external-metrics-exporter port-forward svc/external-metrics-exporter 18080:8080 19090:9090 \
    >/tmp/eme-pf-app.log 2>&1 &
  disown || true
  for _ in $(seq 1 30); do
    if curl -fsS "${HTTP_BASE}/healthz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "exporter API not reachable at ${HTTP_BASE}" >&2
  exit 1
}

ensure_port_forward

echo "==> waiting for checkout-api workload discovery"
WID=""
for _ in $(seq 1 60); do
  payload="$(curl -fsS "${HTTP_BASE}/v1/workloads?tenantId=default")"
  WID="$(python3 -c '
import json,sys
for w in json.load(sys.stdin):
  if w.get("namespace")=="demo-apps" and w.get("name")=="checkout-api" and w.get("active",True):
    print(w["id"]); break
' <<<"$payload" || true)"
  if [[ -n "$WID" ]]; then
    break
  fi
  sleep 2
done
if [[ -z "$WID" ]]; then
  echo "checkout-api workload not discovered" >&2
  curl -fsS "${HTTP_BASE}/v1/workloads?tenantId=default" || true
  exit 1
fi
echo "    workload id: $WID"

echo "==> waiting for declared dependencies (stripe/azure hosts)"
deps_ok=0
for _ in $(seq 1 45); do
  deps="$(curl -fsS "${HTTP_BASE}/v1/workloads/${WID}/dependencies")"
  count="$(python3 -c '
import json,sys
deps=json.load(sys.stdin)
hosts=set()
for d in deps:
  # dependency payloads may embed target hostname in id/attrs; count active edges
  if d.get("active", True):
    hosts.add(d.get("id",""))
print(len(deps))
' <<<"$deps")"
  if [[ "${count:-0}" -ge 5 ]]; then
    deps_ok=1
    break
  fi
  sleep 2
done
if [[ "$deps_ok" -ne 1 ]]; then
  echo "expected >=5 declared deps for checkout-api, got:" >&2
  curl -fsS "${HTTP_BASE}/v1/workloads/${WID}/dependencies" || true
  exit 1
fi

POD="$(kubectl -n "$NS" get pods -l app=checkout-api -o jsonpath='{.items[0].metadata.name}')"
echo "==> posting runtime DNS+flow events for pod ${NS}/${POD}"
curl -fsS -X POST "${HTTP_BASE}/v1/runtime/events" \
  -H 'Content-Type: application/json' \
  -d "$(cat <<EOF
{
  "dns": [
    {"namespace":"${NS}","pod":"${POD}","hostname":"api.stripe.com","ips":["10.0.10.12"]},
    {"namespace":"${NS}","pod":"${POD}","hostname":"demo-pg.postgres.database.azure.com","ips":["10.0.20.5"]},
    {"namespace":"${NS}","pod":"${POD}","hostname":"demo-cache.redis.cache.windows.net","ips":["10.0.20.6"]},
    {"namespace":"${NS}","pod":"${POD}","hostname":"demostorage.blob.core.windows.net","ips":["10.0.20.7"]},
    {"namespace":"${NS}","pod":"${POD}","hostname":"api.vendor.example","ips":["10.0.10.99"]}
  ],
  "flows": [
    {"namespace":"${NS}","pod":"${POD}","dstIp":"10.0.10.12","dstPort":443,"protocol":"tcp"},
    {"namespace":"${NS}","pod":"${POD}","dstIp":"10.0.20.5","dstPort":5432,"protocol":"tcp"},
    {"namespace":"${NS}","pod":"${POD}","dstIp":"10.0.20.6","dstPort":6380,"protocol":"tcp"},
    {"namespace":"${NS}","pod":"${POD}","dstIp":"10.0.20.7","dstPort":443,"protocol":"tcp"},
    {"namespace":"${NS}","pod":"${POD}","dstIp":"10.0.10.99","dstPort":443,"protocol":"tcp"}
  ]
}
EOF
)"
echo

WORKER_POD="$(kubectl -n "$NS" get pods -l app=cache-worker -o jsonpath='{.items[0].metadata.name}')"
echo "==> posting redis runtime evidence for ${NS}/${WORKER_POD}"
curl -fsS -X POST "${HTTP_BASE}/v1/runtime/events" \
  -H 'Content-Type: application/json' \
  -d "$(cat <<EOF
{
  "dns": [
    {"namespace":"${NS}","pod":"${WORKER_POD}","hostname":"demo-cache.redis.cache.windows.net","ips":["10.0.20.6"]}
  ],
  "flows": [
    {"namespace":"${NS}","pod":"${WORKER_POD}","dstIp":"10.0.20.6","dstPort":6380,"protocol":"tcp"}
  ]
}
EOF
)"
echo

echo "==> provider passive RED + rate-limit (Stripe / vendor)"
curl -fsS -X POST "${HTTP_BASE}/v1/providers/passive-red" \
  -H 'Content-Type: application/json' \
  -d '{"hostname":"api.stripe.com","requests":250,"errors":4,"durationSeconds":0.038,"hasLatency":true}' >/dev/null
curl -fsS -X POST "${HTTP_BASE}/v1/providers/passive-red" \
  -H 'Content-Type: application/json' \
  -d '{"hostname":"api.vendor.example","requests":40,"errors":0,"durationSeconds":0.02,"hasLatency":true}' >/dev/null
curl -fsS -X POST "${HTTP_BASE}/v1/providers/rate-limit" \
  -H 'Content-Type: application/json' \
  -d '{"hostname":"api.stripe.com","headers":{"X-RateLimit-Limit":"1000","X-RateLimit-Remaining":"720","X-RateLimit-Reset":"1700000000"}}' >/dev/null

echo "==> summary"
python3 - <<PY
import json, urllib.request
base = "${HTTP_BASE}"

def get(path):
    with urllib.request.urlopen(base + path) as r:
        return json.load(r)

workloads = [w for w in get("/v1/workloads?tenantId=default") if w.get("namespace") == "demo-apps"]
print(f"demo workloads: {len(workloads)}")
for w in workloads:
    print(f"  - {w['kind']}/{w['name']} id={w['id']}")

wid = "${WID}"
deps = get(f"/v1/workloads/{wid}/dependencies")
print(f"checkout-api dependencies: {len(deps)}")
active = 0
high = 0
hosts = []
for d in deps:
    dep = d.get("dependency") or d
    if dep.get("active", True):
        active += 1
    if float(dep.get("confidence") or 0) >= 0.5:
        high += 1
    t = d.get("target") or {}
    host = t.get("hostname") or t.get("name")
    if host:
        hosts.append(host)
print(f"  active={active} confidence>=0.5={high}")
print(f"  hosts: {', '.join(sorted(set(hosts)))}")

quotas = get("/v1/quotas?tenantId=default") or []
print(f"quotas: {len(quotas)}")
idents = get("/v1/identities?tenantId=default") or []
print(f"identities: {len(idents)}")
PY

echo
echo "Inspect:"
echo "  curl \"${HTTP_BASE}/v1/workloads/${WID}/dependencies\""
echo "  curl \"${HTTP_BASE}/v1/dependencies?tenantId=default\""
echo "  curl \"${HTTP_BASE}/v1/quotas?tenantId=default\""
echo "  curl \"${HTTP_BASE}/v1/identities?tenantId=default\""
echo "  curl \"${METRICS_BASE}/metrics\" | grep omnivya_dependency_"
echo "Demo fixtures ready."
