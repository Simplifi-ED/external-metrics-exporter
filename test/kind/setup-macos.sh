#!/usr/bin/env bash
set -euo pipefail

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "This script is intended for macOS (Darwin)." >&2
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=deps.sh
source "$SCRIPT_DIR/deps.sh"

kind_test_require docker kind kubectl
kind_test_require_docker_running
kind_test_require_kind_version

CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"
BASE_CONFIG="$SCRIPT_DIR/kind-config.yaml"
CONFIG_FILE="$BASE_CONFIG"
CONFIG_TMP=""

if [[ -n "${K8S_NODE_IMAGE:-}" ]]; then
  CONFIG_TMP="$(mktemp)"
  sed "s|^    image:.*|    image: ${K8S_NODE_IMAGE}|" "$BASE_CONFIG" > "$CONFIG_TMP"
  CONFIG_FILE="$CONFIG_TMP"
fi

cleanup_config() {
  if [[ -n "$CONFIG_TMP" && -f "$CONFIG_TMP" ]]; then
    rm -f "$CONFIG_TMP"
  fi
}
trap cleanup_config EXIT

if kind_test_cluster_exists "$CLUSTER_NAME"; then
  echo "Kind cluster '$CLUSTER_NAME' already exists."
  echo "To recreate with a newer node image: bash test/kind/teardown.sh && bash test/kind/setup-macos.sh"
else
  echo "Creating kind cluster with node image:"
  grep 'image:' "$CONFIG_FILE"
  kind create cluster --name "$CLUSTER_NAME" --config "$CONFIG_FILE"
fi

kubectl cluster-info --context "kind-$CLUSTER_NAME"
kubectl create namespace external-metrics-exporter --dry-run=client -o yaml | kubectl apply -f -

echo "Kind cluster is ready: kind-$CLUSTER_NAME"
