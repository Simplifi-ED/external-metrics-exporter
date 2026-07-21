#!/usr/bin/env bash
# Post sample DNS + flow events for a discovered pod (Phase 2 smoke helper).
set -euo pipefail

HTTP_BASE="${HTTP_BASE:-http://127.0.0.1:18080}"
NAMESPACE="${NAMESPACE:-external-metrics-exporter}"
POD="${POD:-}"
HOSTNAME="${HOSTNAME:-service.example.com}"
DST_IP="${DST_IP:-10.0.10.12}"

if [[ -z "$POD" ]]; then
  POD="$(kubectl -n "$NAMESPACE" get pods -l app=external-metrics-exporter -o jsonpath='{.items[0].metadata.name}')"
fi

echo "Posting runtime events for pod ${NAMESPACE}/${POD}"

curl -fsS -X POST "${HTTP_BASE}/v1/runtime/events" \
  -H 'Content-Type: application/json' \
  -d "$(cat <<EOF
{
  "dns": [
    {
      "namespace": "${NAMESPACE}",
      "pod": "${POD}",
      "hostname": "${HOSTNAME}",
      "ips": ["${DST_IP}"]
    }
  ],
  "flows": [
    {
      "namespace": "${NAMESPACE}",
      "pod": "${POD}",
      "dstIp": "${DST_IP}",
      "dstPort": 443,
      "protocol": "tcp"
    }
  ]
}
EOF
)"

echo
echo "Done. Inspect with:"
echo "  curl \"${HTTP_BASE}/v1/workloads?tenantId=default\""
