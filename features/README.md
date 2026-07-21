# Gherkin acceptance criteria

Scenarios extracted from [spec.md](../spec.md) and organized for iterative delivery.

## Tags

| Tag | Phase | Description |
|-----|-------|-------------|
| `@phase-0` | Foundation | Config, privacy, persistence, self-metrics |
| `@phase-1` | K8s discovery | Workloads, declared dependencies |
| `@phase-2` | Runtime | DNS + network flow observation |
| `@phase-3` | Azure | Inventory, cluster topology, Private Endpoints |
| `@phase-4` | Confidence | Identity, RBAC, classification, tenancy |
| `@phase-5` | Metrics | Azure Monitor collection, capacity, quota |
| `@phase-6` | Normalization | RED/USE/Golden, profiles, cardinality |
| `@phase-7` | Export | Health, API, Prometheus, events, SLO |
| `@phase-8` | Providers | SaaS adapters, OTLP |
| `@privacy` | Cross-cutting | Secret safety scenarios |
| `@delivery` | Gate | Production readiness checklist |

## Run (once Godog is wired)

```bash
cd external-metrics-exporter

# All scenarios
go test ./test/godog/...

# Single phase
go test ./test/godog/... -godog.tags=@phase-1

# Privacy only
go test ./test/godog/... -godog.tags=@privacy
```

## File index

| File | Spec § | Feature name |
|------|--------|--------------|
| `10-kubernetes-workload-discovery.feature` | 10 | Kubernetes workload discovery |
| `11-declared-dependency-discovery.feature` | 11 | Declared dependency discovery |
| `12-secret-safety.feature` | 12 | Secret protection |
| `13-workload-identity.feature` | 13 | Workload Identity correlation |
| `14-dns-observation.feature` | 14 | DNS dependency observation |
| `15-runtime-network-flow.feature` | 15 | Runtime network flow observation |
| `16-private-endpoint-resolution.feature` | 16 | Azure Private Endpoint resolution |
| `17-azure-resource-inventory.feature` | 17 | Azure resource inventory |
| `18-cluster-infrastructure-discovery.feature` | 18 | Cluster infrastructure discovery |
| `19-active-dependency-classification.feature` | 19 | Active dependency classification |
| `20-metric-definition-discovery.feature` | 20 | Azure metric definition discovery |
| `21-metric-collection.feature` | 21 | Azure metric collection |
| `22-metric-cardinality-control.feature` | 22 | Metric cardinality control |
| `23-capacity-catalog.feature` | 23 | Capacity catalog |
| `24-quota-discovery.feature` | 24 | Quota discovery |
| `25-red-normalization.feature` | 25 | RED signal normalization |
| `26-use-normalization.feature` | 26 | USE signal normalization |
| `27-golden-signals.feature` | 27 | Golden Signal generation |
| `28-azure-storage-observation.feature` | 28 | Azure Storage observation |
| `29-azure-load-balancer-observation.feature` | 29 | Azure Load Balancer observation |
| `30-database-observation.feature` | 30 | Database resource observation |
| `31-cache-observation.feature` | 31 | Cache resource observation |
| `32-messaging-observation.feature` | 32 | Messaging service observation |
| `33-external-provider-discovery.feature` | 33 | External provider discovery |
| `34-external-provider-telemetry.feature` | 34 | External provider telemetry |
| `35-provider-adapter-contract.feature` | 35 | Provider adapter extensibility |
| `36-health-evaluation.feature` | 36 | Dependency health evaluation |
| `37-threshold-management.feature` | 37 | Threshold management |
| `38-blast-radius.feature` | 38 | Blast radius evaluation |
| `39-prometheus-exposition.feature` | 39 | Prometheus metric exposition |
| `40-otlp-export.feature` | 40 | OTLP metric export |
| `41-event-publication.feature` | 41 | Dependency event publication |
| `43-query-api.feature` | 43 | Dependency query API |
| `45-multi-tenancy.feature` | 45 | Tenant isolation |
| `46-azure-authentication.feature` | 46 | Azure access security |
| `47-resilience.feature` | 47 | Service resilience |
| `48-internal-observability.feature` | 48 | Observer self-monitoring |
| `49-global-configuration.feature` | 49 | Global configuration |
| `56-service-level-objectives.feature` | 56 | Observer service-level objectives |
| `60-delivery-criteria.feature` | 60 | Initial delivery criteria |

Business event types are documented in spec §42 (not duplicated as Gherkin).
