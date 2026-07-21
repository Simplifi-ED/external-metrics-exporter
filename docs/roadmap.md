# Roadmap (capability milestones)

No calendar dates. Progress is measured by **exit criteria** and tests.  
See also [PLAN.md](../PLAN.md) (engineering phases) and [spec.md](../spec.md).

Link from README: this file is the **community-facing** roadmap.

| # | Capability | Status | Expected outcome | Exit criteria | Depends on | Contributions sought | Difficulty | Tracking |
|---|------------|--------|------------------|---------------|------------|----------------------|------------|----------|
| 1 | Zero-config Kubernetes discovery | **Implemented** | Workloads → endpoints without per-dep YAML | Kind smoke + e2e declared deps; unit tests in `internal/k8s` | — | More CRD/Gateway hints | M | features 10–13 |
| 2 | Dependency identity resolution | **Implemented** | Stable ids + confidence | `internal/model`, confidence engine tests | 1 | Edge-case host parsers | M | features 13, 19 |
| 3 | Generic probes | **Implemented** | HTTPS/TCP samples without SaaS keys | `internal/probe` tests + kind e2e | 1 | Probe profiles | S | — |
| 4 | Passive telemetry | **Implemented** | DNS/flow + passive RED/rate-limit APIs | API handlers + engine tests | 1–2 | Agent feeders | M | features 14–15, 34 |
| 5 | Azure provider | **Beta** | Inventory + Monitor → normalized signals | Live clients exist; kind may run without Azure | 2 | SKU coverage, real quotas | H | features 16–18, 28–29 |
| 6 | Provider SDK | **Experimental** | Clear Adapter + docs; future `pkg/` | ADR 0001 + docs + mockcloud; second cloud proves freeze | 3–5 | Capability interface split | M | ADR 0001 |
| 7 | AWS provider | **Planned** | Same contract as Azure for core services | RDS/SQS/ALB (or agreed P0) + mocks | 6 | AWS SDK owners | H | `provider/aws` issue |
| 8 | GCP provider | **Planned** | Cloud SQL / Pub/Sub / LB path | One GKE-friendly vertical slice | 6 | GCP SDK owners | H | `provider/gcp` issue |
| 9 | SaaS adapters | **Experimental** | Deep adapters beyond domain match | One live read-only SaaS adapter + tests | 6 | Stripe/GitHub/etc. | M | `provider/saas` |
| 10 | Quotas and limits | **Experimental** | `quota_remaining_ratio` from real APIs | Replace demo `FakeProvider` for Azure; tests | 5 | Quota API mappings | M | features 23–24 |
| 11 | Health evaluation | **Implemented** (endpoints+resources) | `omnivya_dependency_health` | Unit tests `internal/health` | 3–4 | Threshold UX | M | features 36–37 |
| 12 | OTLP export | **Experimental** | Push normalized signals | Protobuf path + backpressure tests | 11 | OTel experts | M | features 40 |
| 13 | Blast-radius queries | **Implemented** | API returns impacted workloads | `internal/blast` tests | 2 | UX / examples | S | features 38, 43 |
| 14 | Production hardening | **In progress** | CI, docs drift checks, Helm optional | CI green; doc check script; no Godog yet | all | CI, Helm, Godog | M | features 47–48, 60 |

## How to help

1. Pick a **Planned** / **Help wanted** row.
2. Open or claim an issue with the right `provider/*` label.
3. Read [CONTRIBUTING.md](../CONTRIBUTING.md) and [provider-architecture.md](provider-architecture.md).
4. Keep dashboards on `omnivya_dependency_*`.
