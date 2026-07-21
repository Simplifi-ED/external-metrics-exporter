#!/usr/bin/env bash
# Lasting port-forwards for kind verification.
# Default: exporter + Grafana + VictoriaMetrics when observability ns exists.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=deps.sh
source "$SCRIPT_DIR/deps.sh"

kind_test_require kubectl curl

CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
NS_APP="${NS_APP:-external-metrics-exporter}"
NS_OBS="${NS_OBS:-observability}"

HTTP_LOCAL_PORT="${HTTP_LOCAL_PORT:-18080}"
METRICS_LOCAL_PORT="${METRICS_LOCAL_PORT:-19090}"
GRAFANA_LOCAL_PORT="${GRAFANA_LOCAL_PORT:-13000}"
VM_LOCAL_PORT="${VM_LOCAL_PORT:-18428}"

# WITH_OBS=0 → exporter only; WITH_OBS=1 force obs; default = auto if ns exists
WITH_OBS="${WITH_OBS:-auto}"

kubectl config use-context "kind-${CLUSTER_NAME}" >/dev/null 2>&1 || true

want_obs=false
case "$WITH_OBS" in
  1|true|yes) want_obs=true ;;
  0|false|no) want_obs=false ;;
  auto)
    if kubectl get ns "$NS_OBS" >/dev/null 2>&1; then
      want_obs=true
    fi
    ;;
  *)
    echo "WITH_OBS must be auto|0|1" >&2
    exit 1
    ;;
esac

echo "==> stopping previous kind port-forwards (if any)"
pkill -f "port-forward svc/external-metrics-exporter" 2>/dev/null || true
pkill -f "port-forward svc/grafana" 2>/dev/null || true
pkill -f "port-forward svc/victoria-metrics" 2>/dev/null || true
# Free local ports if something else holds them.
for p in "$HTTP_LOCAL_PORT" "$METRICS_LOCAL_PORT" "$GRAFANA_LOCAL_PORT" "$VM_LOCAL_PORT"; do
  lsof -ti:"$p" 2>/dev/null | xargs kill -9 2>/dev/null || true
done
sleep 1

PIDS=()
cleanup() {
  echo ""
  echo "==> stopping port-forwards"
  for pid in "${PIDS[@]:-}"; do
    kill "$pid" >/dev/null 2>&1 || true
  done
}
trap cleanup EXIT INT TERM

start_pf() {
  local ns="$1" svc="$2" mapping="$3" log="$4"
  nohup kubectl -n "$ns" port-forward "svc/${svc}" $mapping >"$log" 2>&1 &
  PIDS+=("$!")
}

echo "==> forwarding exporter"
start_pf "$NS_APP" external-metrics-exporter \
  "${HTTP_LOCAL_PORT}:8080 ${METRICS_LOCAL_PORT}:9090" \
  /tmp/eme-pf-app.log
echo "  API:     http://127.0.0.1:${HTTP_LOCAL_PORT}"
echo "  metrics: http://127.0.0.1:${METRICS_LOCAL_PORT}/metrics"

if $want_obs; then
  if ! kubectl -n "$NS_OBS" get svc grafana >/dev/null 2>&1; then
    echo "observability namespace present but grafana svc missing; skip obs PFs" >&2
  else
    echo "==> forwarding observability"
    start_pf "$NS_OBS" grafana "${GRAFANA_LOCAL_PORT}:3000" /tmp/eme-pf-grafana.log
    start_pf "$NS_OBS" victoria-metrics "${VM_LOCAL_PORT}:8428" /tmp/eme-pf-vm.log
    echo "  Grafana: http://127.0.0.1:${GRAFANA_LOCAL_PORT}  (admin/admin)"
    echo "  Dashboard: http://127.0.0.1:${GRAFANA_LOCAL_PORT}/d/eme-observer/external-metrics-exporter"
    echo "  VictoriaMetrics: http://127.0.0.1:${VM_LOCAL_PORT}"
  fi
else
  echo "==> observability skipped (WITH_OBS=0 or ns/${NS_OBS} absent)"
fi

sleep 2

ok=true
if ! curl -fsS "http://127.0.0.1:${HTTP_LOCAL_PORT}/healthz" >/dev/null; then
  echo "exporter healthz failed — see /tmp/eme-pf-app.log" >&2
  ok=false
fi
if $want_obs && kubectl -n "$NS_OBS" get svc grafana >/dev/null 2>&1; then
  if ! curl -fsS "http://127.0.0.1:${GRAFANA_LOCAL_PORT}/api/health" >/dev/null; then
    echo "grafana health failed — see /tmp/eme-pf-grafana.log" >&2
    ok=false
  fi
  if ! curl -fsS "http://127.0.0.1:${VM_LOCAL_PORT}/health" >/dev/null; then
    echo "victoria-metrics health failed — see /tmp/eme-pf-vm.log" >&2
    ok=false
  fi
fi

if ! $ok; then
  exit 1
fi

echo ""
echo "Port-forwards ready. Ctrl-C to stop."
echo "Examples:"
echo "  curl http://127.0.0.1:${HTTP_LOCAL_PORT}/healthz"
echo "  curl \"http://127.0.0.1:${HTTP_LOCAL_PORT}/v1/workloads?tenantId=default\""

# Keep script alive while children run.
while true; do
  for pid in "${PIDS[@]}"; do
    if ! kill -0 "$pid" >/dev/null 2>&1; then
      echo "port-forward pid $pid exited" >&2
      exit 1
    fi
  done
  sleep 2
done
