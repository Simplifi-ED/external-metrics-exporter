# Provider architecture

This document describes how **External Metrics Exporter** extends to cloud and SaaS backends in a **provider-neutral** way. Metric names and dashboards stay on `omnivya_dependency_*` (RED / USE / Golden Signals). Providers supply evidence; the core normalizes and exports.

> **SDK status:** The stable in-tree contract for endpoint-matched providers is `provider.Adapter` ([`internal/provider/adapter.go`](../internal/provider/adapter.go)). There is **no** published `pkg/providersdk` yet. See [ADR 0001](adr/0001-provider-sdk.md). Stabilizing and documenting this contract is a high-priority contribution area.

## Stable contract vs conventions vs experimental

| Layer | Status | What it means |
|-------|--------|----------------|
| `omnivya_dependency_*` Prometheus names + core labels | **Stable contract** | Do not rename; map natives into these signals |
| `provider.Adapter` + `Registry` | **Stable in-tree contract** | Implement and register; may move to `pkg/` later without changing semantics |
| Privacy: never read Secret values | **Stable guarantee** | Non-negotiable |
| Azure Resource Graph + Monitor live clients | **Implemented** (first cloud backend) | Not the only intended cloud |
| Passive RED / rate-limit ingest APIs | **Implemented** | Assisted telemetry |
| Stripe / GitHub domain matchers | **Experimental** | Match + optional mock usage; no live SaaS APIs |
| OTLP export | **Experimental** | JSON queue path; not a drop-in Prom mirror |
| Live Azure quota APIs | **Experimental / incomplete** | `quota.FakeProvider` still wired for demos in `main` |
| AWS / GCP collectors | **Planned** | Contribution guides only |
| External binary / WASM plugins | **Out of scope** | Rejected in ADR 0001 |

---

## 1. Objective of a provider

A provider answers:

1. Does this discovered **endpoint** or **cloud resource** belong to me?
2. What **native telemetry** can I fetch (usage, limits, health)?
3. How do I map that into **normalized signals** without inventing new Prom metric names?

Providers must **not**:

- read Kubernetes Secret values;
- invent high-cardinality Prometheus labels (pod UID, full raw query strings, unbounded ARM paths as label values);
- bypass normalization to emit ad-hoc series that dashboards cannot share;
- require per-resource YAML for every dependency (global config + auto-discovery only).

---

## 2. Provider lifecycle

```mermaid
flowchart LR
  W["Kubernetes workload"] --> D["Discovered dependency<br/>endpoint / resource"]
  D --> P["Provider resource<br/>account / cloud ID"]
  P --> N["Native provider metrics"]
  N --> S["Normalized signal<br/>RED · USE · Golden · quota · health"]
  S --> X["Prometheus / OTLP / Query API"]
```

Runtime stages (code anchors):

| Stage | Packages |
|-------|----------|
| K8s discovery | `internal/k8s`, `internal/engine` |
| Runtime evidence | `internal/runtime`, `POST /v1/runtime/events` |
| Endpoint classification | `internal/provider.Engine.ClassifyEndpoints` |
| Active probes | `internal/probe` |
| Azure inventory + Monitor | `internal/azure/...` |
| Normalize | `internal/normalize`, profiles in `internal/normalize/profiles` |
| Quota / capacity | `internal/quota`, `internal/capacity` |
| Health | `internal/health` |
| Export | `internal/export/prometheus`, `internal/export/otlp` |

---

## 3. Discovery

**Declared (Kubernetes):** env vars, ConfigMap values, Secret *key names* and connection-string *shapes* — host/port/protocol only (`internal/privacy`, `internal/k8s/connections.go`).

**Runtime (assisted):** DNS and network flow events via API.

**Cloud inventory (Azure today):** Resource Graph / ARM-shaped clients under `internal/azure/inventory` (and related packages).

**Provider Match:** `Adapter.Match` decides if an endpoint is owned by a named provider.

---

## 4. Resource resolution

Endpoint → provider account:

- `Adapter.DiscoverAccount(ctx, endpoint) (*Account, error)`
- Stored via `store.UpsertProviderAccount`

Cloud resource ID → metrics subject:

- Azure path uses resource IDs from inventory; normalize attaches `dependency_id` / workload labels at export time.

---

## 5. Metric definition discovery

Azure Monitor: definition listing + collection under `internal/azure/monitor`.

Adapters: `FetchUsage` returns named native-ish samples (`UsageMetric`); the provider engine maps known names into store samples for normalization.

**Gap:** there is no shared `ListMetricDefinitions` interface yet for AWS/GCP.

---

## 6. Metric collection

- Active HTTPS/TCP probes → samples → normalize (`internal/probe`).
- Azure Monitor batch collection (`internal/azure/monitor`).
- Adapter `FetchUsage` / `FetchLimits` during provider engine collect.
- Passive: `POST /v1/providers/passive-red`, `POST /v1/providers/rate-limit`.

---

## 7. Normalization

All paths should land as signals that Prometheus export exposes as:

- `omnivya_dependency_requests_total`
- `omnivya_dependency_errors_total`
- `omnivya_dependency_latency_seconds`
- `omnivya_dependency_utilization_ratio`
- `omnivya_dependency_saturation_ratio`
- `omnivya_dependency_capacity_remaining`
- `omnivya_dependency_quota_remaining_ratio`
- `omnivya_dependency_health`
- `omnivya_dependency_sample_age_seconds`

Profiles: `internal/normalize/profiles`. **Do not** add provider-specific Prom metric names for dashboards.

---

## 8. Quotas and service limits

- `Adapter.FetchLimits` → capacity limits when `Capabilities.Quota` / `FetchLimits` are true.
- `internal/quota.Engine` + `Provider` interface (`ListQuotas`).
- **Honest gap:** production Azure quota fetching is incomplete; demos may use `quota.FakeProvider`.

---

## 9. Health evaluation

- `internal/health.Engine` evaluates subjects from normalized signals / thresholds.
- Adapter `FetchHealth` exists on the contract; **end-to-end persistence of adapter health into `omnivya_dependency_health` is Experimental** — prefer probe + signal-based health today.

---

## 10. Authentication

| Backend | Mechanism today |
|---------|-----------------|
| Azure | `azidentity` / Workload Identity style (`providers.azure.useWorkloadIdentity` in config; live clients in `internal/azure`) |
| Generic HTTPS/TCP | No provider credentials (probe only) |
| Passive ingest | Caller-authenticated at the cluster network layer (no built-in SaaS OAuth) |
| AWS / GCP | **Planned** — see contribution guides |

Never commit credentials. Prefer cloud identity federation.

---

## 11. Error handling

- Partial failure must not stop the process (`PLAN.md` resilience principle).
- Adapter errors increment provider engine error counters; other jobs continue.
- Enrich errors with provider name and operation; **never** attach tokens, connection strings, or Secret material.

Recommended sentinel patterns for contributors (see `mockcloud`): temporary vs rate-limit vs permanent unsupported capability.

---

## 12. Rate limiting

- Respect provider API throttles (Retry-After / cloud-specific).
- Cardinality and collection budgets in config (`cardinality.*`, `collection.batchSize`).
- Passive rate-limit headers can be ingested without calling the SaaS API.

---

## 13. Cache

- SQLite store caches discovered entities and samples (`internal/store`).
- Prefer caching metric definitions (Azure interval `metricDefinitionInterval`) over re-listing every scrape.
- Do not cache Secret values (they are never read).

---

## 14. Prometheus cardinality

Config budgets:

- `cardinality.maxSeriesPerResource`
- `cardinality.maxSeriesGlobal`
- `cardinality.maxDimensionValues`

Label discipline: `tenant_id`, `dependency_id`, `workload`, signal dimensions — avoid unbounded IDs as labels.

---

## 15. Multi-tenancy

`tenantId` / `clusterId` on Kubernetes config and query APIs. Providers must scope account IDs under the tenant they run for. Full hard multi-tenant SaaS isolation is **Planned** / partial (`features/45-multi-tenancy.feature`).

---

## 16. Privacy

- Gate: `internal/privacy` (`privacy.mode: strict` by default in examples).
- Connection-string parsers extract host/port only.
- Kubernetes Secret `.data` / `.stringData` are never read.

---

## 17. Tests

| Level | What |
|-------|------|
| Unit | Table-driven adapter tests; fake clients; `go test ./internal/provider/...` |
| Engine | `internal/provider/engine_test.go` |
| Kind | `test/kind/smoke-phase0.sh`, `e2e-real.sh` (no cloud required with `SKIP_L1=1`) |
| Gherkin | `features/*.feature` — **acceptance specs**; Godog runner not wired yet (**Planned**) |

---

## 18. Internal observability

Internal series such as `omnivya_config_loaded`, `omnivya_store_up` (`internal/metrics`). Prefer adding provider scrape error counters over logging secrets.

---

## 19. Backward compatibility

- Do not rename `omnivya_dependency_*` without a major version + migration note.
- Adding Adapter methods is a breaking Go change — prefer capability flags and optional behaviour first.
- New providers must not require dashboard rewrites.

---

## 20. Pull request checklist

- [ ] Implements `provider.Adapter` (or documented cloud collector path)
- [ ] Registered in `DefaultRegistry()` **or** clearly documented opt-in wiring
- [ ] Maps to existing normalized signals (no one-off Prom names for core boards)
- [ ] Unit tests with fake client / no live credentials
- [ ] Cardinality and privacy reviewed
- [ ] Docs: `docs/providers/<name>.md` + matrix row
- [ ] Config knobs are global, not per-resource lists of IDs

---

## Where to put code

| Kind of work | Location |
|--------------|----------|
| Endpoint / SaaS adapter | `internal/provider/` or `internal/provider/<name>/` |
| Register adapter | `DefaultRegistry()` in `adapter.go` (or config-gated in `main`) |
| Azure-like cloud inventory + metrics | `internal/<cloud>/...` + schedule jobs in `cmd/external-metrics-exporter/main.go` |
| Normalization profiles | `internal/normalize/profiles` |
| Example without cloud | [`mockcloud`](providers/example.md) |

Further reading:

- [Contribute a provider (README)](../README.md#contribute-a-provider)
- [AWS contribution guide](providers/aws-contribution-guide.md) (**Planned** support)
- [GCP contribution guide](providers/gcp-contribution-guide.md) (**Planned**)
- [SaaS provider guide](providers/saas-provider-guide.md)
- [Provider matrix](providers/README.md)
