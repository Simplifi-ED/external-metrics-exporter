# External Dependency Observer — Implementation Plan

Standalone Go service under `external-metrics-exporter/`. No imports from the parent `scalion-audit` module.

**Spec reference:** [spec.md](./spec.md)  
**Acceptance criteria:** Gherkin scenarios in [features/](./features/)

---

## Principles

| Constraint | Decision |
|------------|----------|
| Isolation | Own `go.mod`, own packages, own tests |
| Scope | Infra/runtime evidence only — no source code intelligence |
| Privacy | Never read `Secret.data` / `Secret.stringData`; hostname/port/protocol only |
| Config | Global YAML only — no per-resource configuration |
| Cloud access | Read-only Azure via Workload Identity (no static secrets) |
| Cardinality | Budgets enforced before export |
| Resilience | Partial provider failures must not stop the service |

---

## Module layout (target)

```text
external-metrics-exporter/
├── go.mod
├── cmd/external-metrics-exporter/main.go
├── config.example.yaml
├── PLAN.md
├── spec.md
├── features/                    # Gherkin acceptance criteria
├── internal/
│   ├── config/
│   ├── model/
│   ├── privacy/
│   ├── store/                   # SQLite (phase 0), interface for later backends
│   ├── scheduler/               # discovery/collection intervals
│   ├── k8s/                     # workload discovery + config analysis
│   ├── runtime/
│   │   ├── dns/
│   │   └── flow/
│   ├── azure/
│   │   ├── inventory/
│   │   ├── identity/
│   │   ├── privateendpoint/
│   │   └── monitor/             # metric definitions + collection
│   ├── engine/                  # graph reconcile, confidence, expiration
│   ├── normalize/               # RED, USE, Golden Signals, profiles
│   ├── health/
│   ├── capacity/
│   ├── quota/
│   ├── export/
│   │   ├── prometheus/
│   │   └── otlp/
│   ├── events/
│   ├── api/
│   └── provider/                # ProviderAdapter runtime
└── test/
    ├── godog/                   # step definitions wired to internal packages
    └── fixtures/
```

---

## Iterative delivery

Each phase delivers a **vertically testable slice**. A phase is done when its tagged Gherkin scenarios pass (`@phase-N`).

```text
Phase 0 ──► Phase 1 ──► Phase 2 ──► Phase 3 ──► Phase 4
   │           │           │           │           │
   │           │           │           │           └── confidence + identity
   │           │           │           └── Azure inventory + PE resolution
   │           │           └── runtime DNS + network flows
   │           └── K8s discovery + declared deps
   └── service shell + store + privacy + config

Phase 5 ──► Phase 6 ──► Phase 7 ──► Phase 8
   │           │           │           │
   │           │           │           └── SaaS providers + adapters
   │           │           └── health + blast radius + API
   │           └── metrics collection + normalization
   └── Azure Monitor definitions + capacity + quota
```

### MVP milestones

| Milestone | Phases | Outcome |
|-----------|--------|---------|
| **MVP-A** | 0 → 4 | Dependency graph with evidence and confidence; no Azure metrics yet |
| **MVP-B** | 5 → 7 | Normalized signals, Prometheus export, Query API, blast radius |
| **MVP-C** | 8 | External provider adapters, OTLP, event bus |

**Production gate:** all 30 criteria from spec §60, tracked in [features/60-delivery-criteria.feature](./features/60-delivery-criteria.feature).

---

## Phase 0 — Foundation

**Goal:** Runnable service with persistence, privacy gate, and self-metrics skeleton.

### Deliverables

- `go.mod` (Go 1.26.x)
- HTTP server: `/healthz`, `/readyz`, `/v1/health`
- Prometheus: `/metrics` (internal metrics only at first)
- Config load + validation (`config.example.yaml`)
- SQLite store with migrations
- Privacy engine (strict mode on all JSON/log output)
- Scheduler skeleton (intervals from config, no-op collectors)
- Local `kind` test harness for macOS (`test/kind/`)

### Packages

`cmd/`, `internal/config`, `internal/model`, `internal/privacy`, `internal/store`, `internal/scheduler`

### Features

| File | Tag |
|------|-----|
| [features/49-global-configuration.feature](./features/49-global-configuration.feature) | `@phase-0` |
| [features/12-secret-safety.feature](./features/12-secret-safety.feature) | `@phase-0` `@privacy` |
| [features/48-internal-observability.feature](./features/48-internal-observability.feature) | `@phase-0` (partial) |
| [features/47-resilience.feature](./features/47-resilience.feature) | `@phase-0` (restart scenario only) |

### Exit criteria

- Service starts, persists empty state, survives restart
- Privacy tests block credential patterns in fixtures
- Config intervals parsed and exposed via `/v1/health`

---

## Phase 1 — Kubernetes discovery

**Goal:** Workloads, pods, declared endpoints from config — no runtime yet.

### Deliverables

- K8s informer/list for: Deployment, StatefulSet, DaemonSet, Job, CronJob, Pod, ServiceAccount, ConfigMap (refs), Secret (metadata only), PV/PVC, Ingress, Gateway, HTTPRoute
- Owner chain resolution (Pod → ReplicaSet → Deployment)
- Config analysis: env vars, ConfigMap refs, Secret refs (name/key only)
- Endpoint extraction (hostname, port, protocol)
- CSI mount → `storage-mounted` evidence
- Reconciliation: inactive workloads, preserved history

### Packages

`internal/k8s`, `internal/engine` (upsert + reconcile)

### Features

| File | Tag |
|------|-----|
| [features/10-kubernetes-workload-discovery.feature](./features/10-kubernetes-workload-discovery.feature) | `@phase-1` |
| [features/11-declared-dependency-discovery.feature](./features/11-declared-dependency-discovery.feature) | `@phase-1` |

### Exit criteria

- Query API stub returns workloads and declared dependencies
- No Secret values in store or logs (verified by privacy tests)

**Status:** implemented — see `internal/k8s`, `internal/engine`, `GET /v1/workloads`.

---

## Phase 2 — Runtime observation

**Goal:** DNS and network flow evidence correlated to workloads.

### Deliverables

- Event ingestion API for DNS and flow events (JSON lines or gRPC stream)
- Pod → workload resolution
- Evidence: `dns-observed`, `network-observed`
- Workload-level aggregation (replica fan-in)
- TTL expiration per config (`dnsEvidenceTTL`, `networkEvidenceTTL`)
- Unresolved event counter (internal metric)

### Packages

`internal/runtime/dns`, `internal/runtime/flow`, `internal/engine` (correlation)

### Features

| File | Tag |
|------|-----|
| [features/14-dns-observation.feature](./features/14-dns-observation.feature) | `@phase-2` |
| [features/15-runtime-network-flow.feature](./features/15-runtime-network-flow.feature) | `@phase-2` |

### Exit criteria

- Combined DNS + network correlation produces dual evidence
- Stale evidence expires without deleting history

**Status:** implemented — `POST /v1/runtime/events`, `internal/runtime`, TTL expiration job.

---

## Phase 3 — Azure inventory and topology

**Status:** done (inventory, PE resolution, cluster infra; Azure off by default in local/kind)

**Goal:** Cloud resource graph enrichment and Private Endpoint resolution.

### Deliverables

- Azure Resource Graph inventory (read-only, multi-subscription)
- Supported resource types from spec §4.2
- Cluster infrastructure: LB, public IP, subnets, NAT Gateway, App Gateway
- Private Endpoint chain: IP → NIC → PE → target resource
- Auth via Workload Identity (`azidentity`)
- Scope failure isolation (inaccessible subscription reported, others continue)

### Packages

`internal/azure/inventory`, `internal/azure/privateendpoint`, `internal/azure/cluster`

### Features

| File | Tag |
|------|-----|
| [features/17-azure-resource-inventory.feature](./features/17-azure-resource-inventory.feature) | `@phase-3` |
| [features/18-cluster-infrastructure-discovery.feature](./features/18-cluster-infrastructure-discovery.feature) | `@phase-3` |
| [features/16-private-endpoint-resolution.feature](./features/16-private-endpoint-resolution.feature) | `@phase-3` |
| [features/46-azure-authentication.feature](./features/46-azure-authentication.feature) | `@phase-3` |

### Exit criteria

- **MVP-A gate:** dependency graph queryable with declared + runtime + Azure resolution
- Inaccessible resources not marked deleted

---

## Phase 4 — Identity and confidence

**Status:** done (confidence engine, WI→MI→RBAC, override API, tenant checks)

**Goal:** Classify dependencies as candidate / active / confirmed / rejected.

### Deliverables

- Workload Identity → Managed Identity → federated credential chain
- RBAC role assignments as `authorized` evidence (candidates only)
- Confidence engine with configurable weights and anti-double-counting
- Manual override API (reject / confirm)
- Relationship expiration and reactivation

### Packages

`internal/azure/identity`, `internal/engine` (confidence)

### Features

| File | Tag |
|------|-----|
| [features/13-workload-identity.feature](./features/13-workload-identity.feature) | `@phase-4` |
| [features/19-active-dependency-classification.feature](./features/19-active-dependency-classification.feature) | `@phase-4` |
| [features/45-multi-tenancy.feature](./features/45-multi-tenancy.feature) | `@phase-4` |

### Exit criteria

- RBAC-only deps stay `candidate`
- Runtime evidence promotes to `active`
- Tenant isolation enforced on all queries

---

## Phase 5 — Metrics, capacity, quota

**Status:** done (definitions + TTL cache, batched collection, capacity catalog, quota eval)

**Goal:** Collect Azure Monitor metrics for active dependencies only.

### Deliverables

- Metric definition discovery + TTL cache
- Batch collection (subscription + region grouping, `batchSize` limit)
- Throttling backoff + internal metrics
- Capacity catalog (SKU → limits)
- Quota discovery where provider API exists
- Collect once per resource; derive workload views from graph

### Packages

`internal/azure/monitor`, `internal/capacity`, `internal/quota`

### Features

| File | Tag |
|------|-----|
| [features/20-metric-definition-discovery.feature](./features/20-metric-definition-discovery.feature) | `@phase-5` |
| [features/21-metric-collection.feature](./features/21-metric-collection.feature) | `@phase-5` |
| [features/23-capacity-catalog.feature](./features/23-capacity-catalog.feature) | `@phase-5` |
| [features/24-quota-discovery.feature](./features/24-quota-discovery.feature) | `@phase-5` |

### Exit criteria

- Candidate-only resources skipped by collector
- Last-known sample age exposed on collection failure

---

## Phase 6 — Signal normalization

**Status:** done (RED/USE/Golden Signals, profiles, cardinality budgets)

**Goal:** RED, USE, Golden Signals per resource profile with cardinality control.

### Deliverables

- Normalizer pipeline: raw samples → `NormalizedSignal`
- Resource profiles (spec §58): Storage, LB, Key Vault, Postgres, SQL, Redis, Service Bus, Event Hubs, Cosmos, NAT GW, App Gateway, Generic HTTPS/TCP
- Cardinality controller: dimension allowlist, per-resource + global budgets
- Stable short IDs in metric labels (not full ARM resource IDs)

### Packages

`internal/normalize`, `internal/normalize/profiles`

### Features

| File | Tag |
|------|-----|
| [features/22-metric-cardinality-control.feature](./features/22-metric-cardinality-control.feature) | `@phase-6` |
| [features/25-red-normalization.feature](./features/25-red-normalization.feature) | `@phase-6` |
| [features/26-use-normalization.feature](./features/26-use-normalization.feature) | `@phase-6` |
| [features/27-golden-signals.feature](./features/27-golden-signals.feature) | `@phase-6` |
| [features/28-azure-storage-observation.feature](./features/28-azure-storage-observation.feature) | `@phase-6` |
| [features/29-azure-load-balancer-observation.feature](./features/29-azure-load-balancer-observation.feature) | `@phase-6` |
| [features/30-database-observation.feature](./features/30-database-observation.feature) | `@phase-6` |
| [features/31-cache-observation.feature](./features/31-cache-observation.feature) | `@phase-6` |
| [features/32-messaging-observation.feature](./features/32-messaging-observation.feature) | `@phase-6` |

### Exit criteria

- No zero-valued latency for unsupported resources
- Global series budget drops lower-priority series deterministically

---

## Phase 7 — Health, API, export

**Status:** done (health, blast radius, Prometheus export, Query API, events)

**Goal:** Operator-facing surfaces — Prometheus, Query API, blast radius.

### Deliverables

- Health engine with resource profiles and threshold hierarchy (global → type → tenant)
- Prometheus exporter (`/metrics` on `:9090`)
- Query API (spec §44)
- Blast radius: direct + transitive, with confidence and criticality
- Event publication for health/dependency state changes (bounded buffer)

### Packages

`internal/health`, `internal/api`, `internal/export/prometheus`, `internal/events`

### Features

| File | Tag |
|------|-----|
| [features/36-health-evaluation.feature](./features/36-health-evaluation.feature) | `@phase-7` |
| [features/37-threshold-management.feature](./features/37-threshold-management.feature) | `@phase-7` |
| [features/38-blast-radius.feature](./features/38-blast-radius.feature) | `@phase-7` |
| [features/39-prometheus-exposition.feature](./features/39-prometheus-exposition.feature) | `@phase-7` |
| [features/41-event-publication.feature](./features/41-event-publication.feature) | `@phase-7` |
| [features/43-query-api.feature](./features/43-query-api.feature) | `@phase-7` |
| [features/47-resilience.feature](./features/47-resilience.feature) | `@phase-7` (full) |
| [features/48-internal-observability.feature](./features/48-internal-observability.feature) | `@phase-7` (full) |
| [features/56-service-level-objectives.feature](./features/56-service-level-objectives.feature) | `@phase-7` |

### Exit criteria

- **MVP-B gate:** Prometheus scrape returns normalized metrics; API returns blast radius
- Health change events deduplicated

---

## Phase 8 — External providers and OTLP

**Status:** done (adapter registry, passive RED, rate-limit headers, bounded OTLP queue)

**Goal:** SaaS dependencies and optional OTLP export.

### Deliverables

- `ProviderAdapter` interface + registry
- Generic HTTPS/TCP provider matching
- Passive RED from traces/runtime metadata
- Rate-limit header extraction
- OTLP metrics exporter (optional, config-gated)

### Packages

`internal/provider`, `internal/export/otlp`

### Features

| File | Tag |
|------|-----|
| [features/33-external-provider-discovery.feature](./features/33-external-provider-discovery.feature) | `@phase-8` |
| [features/34-external-provider-telemetry.feature](./features/34-external-provider-telemetry.feature) | `@phase-8` |
| [features/35-provider-adapter-contract.feature](./features/35-provider-adapter-contract.feature) | `@phase-8` |
| [features/40-otlp-export.feature](./features/40-otlp-export.feature) | `@phase-8` |

### Exit criteria

- **MVP-C gate:** third-party endpoint visible with passive telemetry
- OTLP failure does not grow memory unbounded

---

## Test strategy

### Gherkin (acceptance)

- Runner: [Godog](https://github.com/cucumber/godog) under `test/godog/`
- Filter by phase: `go test ./test/godog -godog.tags=@phase-1`
- Step definitions call internal packages with in-memory store + fixtures
- No live cluster required for unit/acceptance tests

### Layers

| Layer | Scope | Command (target) |
|-------|-------|------------------|
| Unit | packages, pure logic | `go test ./internal/...` |
| Acceptance | Gherkin scenarios | `go test ./test/godog/...` |
| Integration | fake K8s/Azure via httptest | `go test ./test/integration/...` |
| Live | optional, manual | documented in README, not CI default |

### Privacy gate

Every JSON-producing code path must pass `internal/privacy` strict mode. Dedicated fixtures in `test/fixtures/privacy/`.

---

## Suggested implementation order (first 2 weeks)

| Day | Task |
|-----|------|
| 1–2 | Phase 0: `go.mod`, config, store, HTTP shell, privacy |
| 3–4 | Phase 1: K8s discovery + declared deps + Godog wiring |
| 5–6 | Phase 2: runtime event ingestion (fixtures first) |
| 7–8 | Phase 3: Azure inventory mock + PE resolver |
| 9–10 | Phase 4: confidence engine + tenant isolation |

Phases 5–8 follow once MVP-A is demoable on a dev cluster.

---

## Out of scope (initial version)

Per spec §59:

- Cloud resource modification, auto-scaling, remediation
- TLS decryption, secret value inspection, full log collection
- Replacement of Azure Monitor or OpenTelemetry
- Exhaustive Azure/SaaS coverage
- AI-generated limits or dependencies without evidence

---

## Configuration reference

See [config.example.yaml](./config.example.yaml) and spec §50.

---

## Related documents

| Document | Role |
|----------|------|
| [spec.md](./spec.md) | Full product specification |
| [features/README.md](./features/README.md) | Gherkin index and tagging |
| [features/60-delivery-criteria.feature](./features/60-delivery-criteria.feature) | Production readiness checklist |
