#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=deps.sh
source "$SCRIPT_DIR/deps.sh"

kind_test_require kind

CLUSTER_NAME="${CLUSTER_NAME:-external-metrics-exporter}"

if kind_test_cluster_exists "$CLUSTER_NAME"; then
  kind delete cluster --name "$CLUSTER_NAME"
  echo "Deleted kind cluster '$CLUSTER_NAME'."
else
  echo "Kind cluster '$CLUSTER_NAME' does not exist."
fi
