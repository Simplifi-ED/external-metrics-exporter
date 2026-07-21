# GCP contribution guide (proposal)

> **Status: Planned / Help wanted.** No GCP collector ships today. Same metric contract as Azure and probes: **`omnivya_dependency_*`**. Architecture: [provider-architecture.md](../provider-architecture.md).

## Suggested stack

| Concern | Approach |
|---------|----------|
| Auth | [Workload Identity Federation](https://cloud.google.com/iam/docs/workload-identity-federation) for GKE — no JSON keys in git |
| Inventory | Cloud Asset Inventory / resource Manager + hostname hints from K8s |
| Metrics | Cloud Monitoring (`monitoring.googleapis.com`) |
| Quotas | Service Usage / Cloud Quotas APIs |
| Linked to GKE | Prefer project/cluster annotations and private DNS names over scraping Secrets |

## Priority services (proposal)

| Service | Discovery hints | RED / USE focus |
|---------|-----------------|-----------------|
| Cloud SQL | `*.sql.goog` / connection name | Connections, CPU, disk, lag |
| Memorystore | Redis/Memcached hostnames | Memory, evictions, connections |
| Pub/Sub | topic/subscription ids in config | Publish/ack rates, backlog (saturation) |
| Cloud Storage | bucket hostname / API | Request rates, errors (ops) |
| Load Balancing | LB IP / hostname | RPS, latency, backend errors |
| API Gateway | gateway hostname | Count, latency, 5xx |
| GKE-linked | same cluster project resources | Tie inventory to workloads |

## Mapping

Reuse Azure’s mental model: list definitions → collect samples → normalize → health/quota → Prometheus. Do not invent GCP-specific Prom metric names for the SRE board.

## Testing

- Fake Monitoring client interfaces
- Unit tests without GCP projects
- Kind + synthetic hostnames before live APIs

## IAM starting point

Read-only Monitoring + Asset Inventory + Service Usage. Never grant secret Accessor roles for dependency discovery.

Tracking: open an issue labeled `provider/gcp` before large PRs.
