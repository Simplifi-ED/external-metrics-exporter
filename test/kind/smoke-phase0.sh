#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
KIND_DIR="$ROOT_DIR/test/kind"
MANIFEST="$KIND_DIR/manifests/phase0.yaml"
CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
IMAGE_NAME="${IMAGE_NAME:-external-metrics-exporter:dev}"
NAMESPACE="external-metrics-exporter"

# shellcheck source=deps.sh
source "$KIND_DIR/deps.sh"

kind_test_require docker kind kubectl curl
kind_test_require_docker_running
kind_test_require_kind_version

echo "==> ensuring kind cluster exists"
bash "$KIND_DIR/setup-macos.sh"

echo "==> building local image $IMAGE_NAME"
docker build -t "$IMAGE_NAME" "$ROOT_DIR"

echo "==> loading image into kind cluster"
kind load docker-image "$IMAGE_NAME" --name "$CLUSTER_NAME"

echo "==> deploying phase0 manifests"
kubectl apply -f "$MANIFEST"
kubectl -n "$NAMESPACE" rollout status deployment/external-metrics-exporter --timeout=120s

echo "==> port-forward service for checks"
kubectl -n "$NAMESPACE" port-forward svc/external-metrics-exporter 18080:8080 19090:9090 >/tmp/external-metrics-exporter-port-forward.log 2>&1 &
PF_PID=$!
cleanup() {
  kill "$PF_PID" >/dev/null 2>&1 || true
}
trap cleanup EXIT
sleep 2

echo "==> checking /healthz"
curl -fsS "http://127.0.0.1:18080/healthz" >/dev/null

echo "==> checking /readyz"
curl -fsS "http://127.0.0.1:18080/readyz" >/dev/null

echo "==> checking /v1/health"
curl -fsS "http://127.0.0.1:18080/v1/health" | grep -q '"status":"ok"'

echo "==> checking /metrics"
curl -fsS "http://127.0.0.1:19090/metrics" | grep -q '^omnivya_config_loaded'
curl -fsS "http://127.0.0.1:19090/metrics" | grep -q '^omnivya_store_up'

echo "==> checking /v1/workloads"
curl -fsS "http://127.0.0.1:18080/v1/workloads?tenantId=default" >/dev/null

echo "Phase 0/1 kind smoke test passed."
