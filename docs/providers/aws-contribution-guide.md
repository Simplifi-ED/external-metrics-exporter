# AWS contribution guide (proposal)

> **Status: Planned / Help wanted.** This repository does **not** ship an AWS collector yet. This document is an open blueprint for contributors. Follow the shared contract in [provider-architecture.md](../provider-architecture.md) and [ADR 0001](../adr/0001-provider-sdk.md).

Goal: discover AWS-backed dependencies used by Kubernetes workloads, collect CloudWatch (and related) telemetry, and emit **`omnivya_dependency_*`** — the same series Azure and probes already feed.

## Suggested stack

| Concern | Approach |
|---------|----------|
| Auth | [IRSA](https://docs.aws.amazon.com/eks/latest/userguide/iam-roles-for-service-accounts.html) (EKS) or equivalent federated identity — no static keys in config |
| SDK | [AWS SDK for Go v2](https://github.com/aws/aws-sdk-go-v2) |
| Inventory | Resource Groups Tagging API, Cloud Control, or service-specific `List*` + hostname/ARN hints from K8s discovery |
| Metrics | CloudWatch `GetMetricData` / `ListMetrics` with tight dimensions |
| Quotas | [Service Quotas](https://docs.aws.amazon.com/servicequotas/) APIs |
| Throttling | Respect `ThrottlingException`; exponential backoff; budget API calls |
| Pagination | Always page; never assume one response |
| Cost | CloudWatch `GetMetricData` and high-cardinality dimensions cost money — cache definitions, bound lookback, share scrapes |
| Freshness | Expose age via `omnivya_dependency_sample_age_seconds` |
| Cardinality | Map to existing low-cardinality labels only |
| Secrets Manager | **Metadata references only** (ARN / name). **Never** fetch or export secret values |

## Discovery inputs (from this project)

Reuse Kubernetes declared deps + runtime endpoints (`internal/k8s`, `internal/runtime`). Resolve:

- hostname → AWS public endpoint patterns (e.g. `*.rds.amazonaws.com`)
- ARN in env/ConfigMap (non-secret)
- tags: `kubernetes.io/cluster/...`, app labels if present on AWS resources

Do **not** read Secret values to find passwords for RDS.

## Mapping to `omnivya_dependency_*`

| Signal | Typical AWS natives (examples) |
|--------|--------------------------------|
| requests | ALB `RequestCount`, API GW `Count`, SQS `NumberOfMessagesSent` |
| errors | ALB `HTTPCode_Target_5XX_Count`, API GW `5XXError`, RDS errors |
| latency | ALB `TargetResponseTime`, API GW `Latency`, RDS `ReadLatency` |
| utilization / saturation | RDS `CPUUtilization`, ElastiCache `DatabaseMemoryUsagePercentage`, queue depth vs backlog |
| quota remaining | Service Quotas usage vs limit |
| health | Combined thresholds via `internal/health` — not a separate Prom metric name |

## Minimal IAM (starting point)

Prefer read-only:

- `cloudwatch:GetMetricData`, `cloudwatch:ListMetrics`
- `tag:GetResources` (or service list permissions)
- `servicequotas:ListServiceQuotas`, `servicequotas:GetServiceQuota`
- Per-service describe APIs as needed

No `secretsmanager:GetSecretValue`.

## Testing strategy

1. Interfaces for CloudWatch / tagging clients; table-driven unit tests
2. Optional LocalStack only where it faithfully models the API you call
3. Kind e2e with **fake** hostnames + injected samples (see `mockcloud`) before live AWS

## Initial service matrix (proposal)

| Service | Discovery | RED | USE | Quotas | Difficulty | Cost risk | Priority |
|---------|-----------|-----|-----|--------|------------|-----------|----------|
| RDS | hostname / ARN / tags | Conn + latency/errors metrics | CPU, memory, storage | Instance / connection quotas | M | Med | **P0** |
| ElastiCache | hostname / tags | Cmds / evictions as errors proxy | Memory, CPU, connections | Node limits | M | Med | **P0** |
| SQS | queue URL / ARN in config | Sent/received/deleted | Age of oldest, visible msgs | API TPS quotas | S | Low–Med | **P0** |
| SNS | topic ARN | Publish failures | — | TPS | S | Low | P1 |
| MSK | bootstrap host | — / broker metrics | Disk, CPU | Broker quotas | H | Med–High | P2 |
| DynamoDB | table name / ARN | Consumed RCU/WCU, errors | Throttles as saturation | Table + account quotas | M | Med | **P0** |
| API Gateway | execute-api hostname | Count, 4xx/5xx, latency | — | Throttle quotas | M | Med | P1 |
| ALB | DNS name | RequestCount, 5xx, latency | HealthyHostCount | — | M | Med | **P0** |
| OpenSearch | domain endpoint | — | CPU, JVM, storage | Domain limits | H | High | P2 |
| Secrets Manager | ARN reference only | — | — | API TPS | S | Low | metadata only |

## PR expectations

- New code under `internal/aws/...` (suggested) + jobs in `main`
- Normalize into existing signals
- Docs row in [README matrix](README.md)
- No dashboard rename

Tracking: open a GitHub issue with label `provider/aws` before large implementation PRs (create the issue if none exists yet — do not invent URLs).
