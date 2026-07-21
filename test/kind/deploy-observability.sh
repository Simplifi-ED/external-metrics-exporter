#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KIND_DIR="$ROOT_DIR/test/kind"
MANIFEST="$KIND_DIR/manifests/observability.yaml"
CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
NS_OBS=observability
NS_APP=external-metrics-exporter

# shellcheck source=deps.sh
source "$KIND_DIR/deps.sh"

kind_test_require kubectl curl
kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null

DASHBOARD_JSON="$KIND_DIR/dashboards/omnivya-dependency-sre.json"

echo "==> applying SRE dashboard ConfigMap (Golden / RED / USE)"
# Namespace + dashboard must exist before Grafana mounts the ConfigMap.
kubectl create namespace "$NS_OBS" --dry-run=client -o yaml | kubectl apply -f -
kubectl -n "$NS_OBS" create configmap grafana-dashboard-observer \
  --from-file=observer.json="$DASHBOARD_JSON" \
  --dry-run=client -o yaml | kubectl apply -f -

echo "==> deploying VictoriaMetrics + Grafana"
kubectl apply -f "$MANIFEST"

# Prometheus scrape is the primary path for kind. Our OTLP exporter currently
# emits JSON; VictoriaMetrics expects OTLP/protobuf, so leave OTLP disabled.

kubectl -n "$NS_OBS" rollout status deployment/victoria-metrics --timeout=180s
kubectl -n "$NS_OBS" rollout status deployment/grafana --timeout=180s
kubectl -n "$NS_APP" rollout status deployment/external-metrics-exporter --timeout=120s

# Pick up dashboard / datasource changes when Grafana was already running.
kubectl -n "$NS_OBS" rollout restart deployment/grafana >/dev/null
kubectl -n "$NS_OBS" rollout status deployment/grafana --timeout=180s

echo "==> port-forwards + seed sample telemetry"
pkill -f "port-forward svc/external-metrics-exporter" 2>/dev/null || true
pkill -f "port-forward svc/grafana" 2>/dev/null || true
pkill -f "port-forward svc/victoria-metrics" 2>/dev/null || true
sleep 1

nohup kubectl -n "$NS_APP" port-forward svc/external-metrics-exporter 18080:8080 19090:9090 >/tmp/eme-pf-app.log 2>&1 &
nohup kubectl -n "$NS_OBS" port-forward svc/grafana 13000:3000 >/tmp/eme-pf-grafana.log 2>&1 &
nohup kubectl -n "$NS_OBS" port-forward svc/victoria-metrics 18428:8428 >/tmp/eme-pf-vm.log 2>&1 &
disown || true
sleep 3

curl -fsS -X POST "http://127.0.0.1:18080/v1/providers/passive-red" \
  -H 'Content-Type: application/json' \
  -d '{"hostname":"api.stripe.com","requests":120,"errors":3,"durationSeconds":0.042,"hasLatency":true}' >/dev/null
curl -fsS -X POST "http://127.0.0.1:18080/v1/providers/rate-limit" \
  -H 'Content-Type: application/json' \
  -d '{"hostname":"api.stripe.com","headers":{"X-RateLimit-Limit":"1000","X-RateLimit-Remaining":"800","X-RateLimit-Reset":"1700000000"}}' >/dev/null

echo "==> waiting for VictoriaMetrics scrape (omnivya_store_up)"
ok=0
for _ in $(seq 1 40); do
  if curl -fsS -G 'http://127.0.0.1:18428/api/v1/query' \
    --data-urlencode 'query=omnivya_store_up' \
    | grep -q '"value"'; then
    ok=1
    break
  fi
  sleep 2
done
if [[ "$ok" -ne 1 ]]; then
  echo "VictoriaMetrics did not see omnivya_store_up yet" >&2
  curl -fsS -G 'http://127.0.0.1:18428/api/v1/query' --data-urlencode 'query=up' || true
  kubectl -n "$NS_OBS" logs -l app=victoria-metrics --tail=40 || true
  exit 1
fi

echo
echo "Observability stack ready."
echo "  Grafana:          http://127.0.0.1:13000  (admin/admin, anonymous Viewer)"
echo "  Dashboard:        http://127.0.0.1:13000/d/eme-observer/omnivya-dependency-sre-golden-red-use"
echo "  VictoriaMetrics:  http://127.0.0.1:18428"
echo "  Exporter API:     http://127.0.0.1:18080"
echo "  Exporter metrics: http://127.0.0.1:19090/metrics"
echo
curl -fsS -G 'http://127.0.0.1:18428/api/v1/query' --data-urlencode 'query=omnivya_store_up' | python3 -m json.tool | head -40
curl -fsS -G 'http://127.0.0.1:18428/api/v1/query' --data-urlencode 'query=omnivya_dependency_quota_remaining_ratio' | python3 -m json.tool | head -40
