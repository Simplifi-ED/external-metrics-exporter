# External Metrics Exporter

[![CI](https://github.com/Simplifi-ED/external-metrics-exporter/actions/workflows/ci.yml/badge.svg)](https://github.com/Simplifi-ED/external-metrics-exporter/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-0B3D2E.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![Contributor Covenant](https://img.shields.io/badge/Contributor%20Covenant-2.1-4C1.svg)](CODE_OF_CONDUCT.md)

**Kubernetes external dependency metrics exporter** — discover what your workloads call outside the cluster, collect cloud and SaaS telemetry, and export a stable Prometheus contract (`omnivya_dependency_*`) built on Golden Signals, RED, and USE.

Independent of Omnivya product deployments: same binary, MIT license, own module. Omnivya® is a trademark of Simplifi-ED; the `omnivya_` metric prefix is product branding (MIT does not grant trademark rights).

<p align="center">
  <img src="docs/images/grafana-dependency-sre.jpeg" alt="Grafana SRE dashboard — Golden Signals, RED, USE, health" width="920" />
</p>

<p align="center">
  <sub>kind demo · VictoriaMetrics + Grafana · <a href="test/kind/dashboards/omnivya-dependency-sre.json">dashboard JSON</a></sub>
</p>

---

## Status

**Early / usable on kind.** Core path works: Kubernetes discovery → probes / ingest → normalize → Prometheus + Query API. Azure Resource Graph + Azure Monitor clients exist (**Beta**, first cloud backend — not the end state). AWS/GCP collectors are **Planned**. The extension seam for SaaS/endpoint providers is in-tree `provider.Adapter` ([ADR 0001](docs/adr/0001-provider-sdk.md)); it is **not** yet a versioned public `pkg/` SDK — expect iteration. Cloud backends (Azure today) still wire collectors in `internal/azure` + `main`, so a full AWS port is more than a single Adapter file.

Honest limits: Gherkin under `features/` is the acceptance spec (Godog CI **Planned**); Azure quotas may still use a fake provider in demos; Stripe/GitHub adapters are domain matchers (**Experimental**); OTLP export is **Experimental**.

Community roadmap: [docs/roadmap.md](docs/roadmap.md).

---

## Why this exists

Cloud exporters (Azure Monitor, CloudWatch, GCP Monitoring) are excellent **per cloud**. They do not, by themselves:

- discover which **Kubernetes workloads** depend on which external systems;
- keep a **single RED/USE/Golden** series set across Azure *and* SaaS *and* generic HTTPS;
- refuse to read Secret values while still finding database hosts.

This project is a **dependency observer + normalizer** in front of those sources — not a replacement for Prometheus, OpenTelemetry, or native cloud exporters.

**Zero-config (precise meaning):** no per-resource metric YAML. You configure the service globally (`config.example.yaml`); dependencies are discovered from workload config metadata, optional runtime evidence, and (when enabled) cloud inventory. You still need cluster access, and cloud credentials only for cloud backends you enable.

---

## Benefits

- Automatic discovery of external dependencies from Kubernetes workloads (env, ConfigMaps, connection-string *shapes*)
- Normalized `omnivya_dependency_*` metrics (provider-neutral dashboards)
- Active probes + optional Azure Monitor + passive RED/rate-limit ingest
- Privacy guarantee: **never reads Kubernetes Secret values**
- Extension path for AWS, GCP, and SaaS via documented adapters ([Contribute a provider](#contribute-a-provider))

---

## What this looks like in practice

### 1. App uses managed PostgreSQL

| | |
|--|--|
| Discovers | Host/port from a connection string *shape* in ConfigMap/env (not the password) |
| Does not read | Secret `.data` / password fields |
| Provider | Generic TCP/HTTPS probes today; Azure Monitor **Beta** if the DB is an Azure resource in inventory |
| Metrics | `omnivya_dependency_latency_seconds`, `errors_total`, `health`, … |
| PromQL | `max by (dependency_id) (omnivya_dependency_latency_seconds)` |
| SRE outcome | Is Postgres slow or erroring independently of the Deployment? |

### 2. Worker depends on a cloud queue

| | |
|--|--|
| Discovers | Queue hostname / endpoint from declared config or runtime DNS |
| Does not read | Broker credentials in Secrets |
| Provider | Probes + passive RED today; **AWS SQS Planned** ([guide](docs/providers/aws-contribution-guide.md)) |
| Metrics | requests/errors/latency; saturation when queue depth is mapped (**target contract** for AWS) |
| PromQL | `omnivya_dependency_saturation_ratio` (when USE samples exist) |
| SRE outcome | Is backlog / vendor side explaining consumer lag? |

### 3. API calls a SaaS with rate limits

| | |
|--|--|
| Discovers | `api.stripe.com`-style hosts via domain match (**Experimental** identity) + probes |
| Does not read | API keys in Secrets |
| Provider | Probe + `POST /v1/providers/rate-limit` / passive RED |
| Metrics | `omnivya_dependency_quota_remaining_ratio`, latency, errors |
| PromQL | `omnivya_dependency_quota_remaining_ratio < 0.1` |
| SRE outcome | Are we near a vendor limit before 429s cascade into SLOs? |

Blast radius: `GET /v1/blast-radius/{dependencyId}` (see Query API).

---

## What it discovers automatically

- Workloads and declared external endpoints (Kubernetes)
- Standard DB/broker URL hosts (Postgres, MySQL, MongoDB, SQL Server, Redis, AMQP, …) without passwords
- Optional runtime DNS / flow evidence (`POST /v1/runtime/events`)
- Optional Azure inventory when `providers.azure.enabled=true` (**Beta**)

## What it exports

Prometheus (default `:9090/metrics`), including:

```text
omnivya_dependency_requests_total
omnivya_dependency_errors_total
omnivya_dependency_latency_seconds
omnivya_dependency_utilization_ratio
omnivya_dependency_saturation_ratio
omnivya_dependency_capacity_remaining
omnivya_dependency_quota_remaining_ratio
omnivya_dependency_health          # 0 unknown · 1 healthy · 2 degraded · 3 critical
omnivya_dependency_sample_age_seconds
```

Also: HTTP Query API (`/v1/dependencies`, `/v1/signals`, `/v1/dependency-health`, …), optional OTLP (**Experimental**), event bus when enabled.

Full behaviour contract: [spec.md](spec.md).

---

## How it works

```mermaid
flowchart LR
  W[K8s workload] --> D[Dependency]
  D --> P[Provider / probe / Azure]
  P --> N[Normalize RED·USE·Golden]
  N --> X[Prometheus / API]
```

Details: [docs/provider-architecture.md](docs/provider-architecture.md).

### Example: Kubernetes → dependency → metric

1. Deployment env references `postgres://app@db.example:5432/app` in a ConfigMap (or key-name hint on a Secret ref).
2. Discovery stores endpoint `db.example:5432` — **not** the password.
3. Probe or cloud collector writes samples; normalize emits `omnivya_dependency_latency_seconds{dependency_id="…"}`.
4. Grafana board scrapes VictoriaMetrics / Prometheus.

---

## Quick start (no cloud account)

**Goal:** see `omnivya_dependency_*` on a local kind cluster (macOS or Linux). Budget ~5–15 minutes depending on image pulls (first run is slower than five minutes).

### Prerequisites

- Docker or Rancher Desktop (`docker info`)
- Go **1.26.x** (for unit tests)
- `kind` v0.32+, `kubectl`, `curl`, `python3`

### Steps

```bash
git clone https://github.com/Simplifi-ED/external-metrics-exporter.git
cd external-metrics-exporter

# 1) Unit tests (always)
go test ./...

# 2) Create kind cluster + build/load image + smoke API
bash test/kind/smoke-phase0.sh
# Expected: "Phase 0/1 kind smoke test passed."

# 3) Offline-friendly e2e (probes + mock deps; no public egress required)
SKIP_L1=1 bash test/kind/e2e-real.sh
# Expected: PASS lines for L2/L3; omnivya_dependency_* present

# 4) Observability stack + port-forward
bash test/kind/deploy-observability.sh
bash test/kind/port-forward.sh
```

| Check | Expected |
|-------|----------|
| `curl -fsS http://127.0.0.1:18080/healthz` | OK |
| `curl -fsS http://127.0.0.1:19090/metrics \| grep omnivya_dependency_` | Series present after e2e |
| Grafana `http://127.0.0.1:13000` | `admin` / `admin` · dashboard uid `eme-observer` |

Example PromQL:

```promql
max by (dependency_id) (omnivya_dependency_health)
```

Cleanup:

```bash
bash test/kind/teardown.sh
```

Troubleshooting: [test/kind/README.md](test/kind/README.md).  
Idempotent cluster create: `bash test/kind/setup.sh`.

---

## Architecture

| Area | Location |
|------|----------|
| Entrypoint | `cmd/external-metrics-exporter` |
| K8s discovery | `internal/k8s`, `internal/engine` |
| Privacy | `internal/privacy` |
| Probes / providers | `internal/probe`, `internal/provider` |
| Azure | `internal/azure/...` |
| Normalize / health / quota | `internal/normalize`, `internal/health`, `internal/quota` |
| Export | `internal/export/prometheus`, `internal/export/otlp` |

---

## Stable metrics contract

Dashboards must keep using **`omnivya_dependency_*`**. New providers map natives into these signals; they must not require board rewrites. Cardinality budgets live under `cardinality` in config.

---

## Providers supported

See the full matrix: [docs/providers/README.md](docs/providers/README.md).

| Tier | Examples |
|------|----------|
| Stable | Generic HTTPS/TCP probes, passive RED, rate-limit ingest |
| Beta | Azure inventory + Azure Monitor |
| Experimental | Stripe/GitHub matchers, mockcloud (`EME_ENABLE_MOCKCLOUD=1`), OTLP |
| Planned | AWS, GCP, deep SaaS APIs |

Azure is the **first** cloud backend, not the product ceiling.

---

## Contribute a provider

A **provider** matches discovered endpoints (or cloud resources), optionally resolves an account/resource id, fetches usage/limits/health, and leaves **normalization + Prometheus names** to the core.

**Does:** Match, discover, fetch, map to samples the normalize layer understands, respect privacy and cardinality.  
**Does not:** Read Secret values, invent one-off dashboard metric names, require per-dependency YAML lists, log credentials.

### Contract today

```text
provider.Adapter  (internal/provider/adapter.go)
  Name / Match / Capabilities
  DiscoverAccount / FetchUsage / FetchLimits / FetchHealth
Registry + DefaultRegistry()
```

> **Provider SDK:** Stabilization of this contract (and a future `pkg/providersdk`) is a **priority contribution**. Until then, implement against `internal/provider`. See [ADR 0001](docs/adr/0001-provider-sdk.md).

### Seven steps

1. Read [provider architecture](docs/provider-architecture.md) and [example mockcloud](docs/providers/example.md).
2. Copy `internal/provider/mockcloud` → `internal/provider/<yourname>` (or `internal/aws/...` for cloud inventory).
3. Implement `Adapter` (or Azure-like collector jobs) with an **injectable client**.
4. Register via `DefaultRegistry()` or config/env-gated wiring in `main` (see `EME_ENABLE_MOCKCLOUD`).
5. Map metrics to RED / USE / Golden / quota / health — **no new Prom names for the SRE board**.
6. Add table-driven unit tests; run `go test ./...`; optionally `SKIP_L1=1 bash test/kind/e2e-real.sh`.
7. Update [docs/providers/README.md](docs/providers/README.md) + open a PR with the checklist in [CONTRIBUTING.md](CONTRIBUTING.md).

**Direct links**

- [Provider architecture](docs/provider-architecture.md)
- [Contributing guide](CONTRIBUTING.md)
- [Providers wanted (matrix)](docs/providers/README.md)

---

## Local development

```bash
go test ./...
go build -o bin/external-metrics-exporter ./cmd/external-metrics-exporter
./bin/external-metrics-exporter -config config.example.yaml
```

Kind: [test/kind/README.md](test/kind/README.md).

---

## Tests

| Suite | Command |
|-------|---------|
| Unit | `go test ./...` |
| Kind smoke | `bash test/kind/smoke-phase0.sh` |
| Kind e2e | `SKIP_L1=1 bash test/kind/e2e-real.sh` |
| Docs drift | `bash scripts/check-docs.sh` |
| Gherkin | `features/*.feature` (spec only until Godog lands) |

---

## Roadmap

[docs/roadmap.md](docs/roadmap.md) — capability milestones, not dates.

---

## Security and privacy

- Never read Kubernetes `Secret` `.data` / `.stringData`
- Privacy gate in strict mode for redaction helpers
- No credentials in git; prefer cloud workload identity
- Report sensitive issues to **etienne@omnivya.fr**

---

## Documentation

| Doc | Purpose |
|-----|---------|
| [AGENTS.md](AGENTS.md) | Guidance for AI coding agents |
| [docs/ci.md](docs/ci.md) | How to enable GitHub Actions (workflow template) |
| [spec.md](spec.md) | Behaviour specification |
| [PLAN.md](PLAN.md) | Engineering phases |
| [docs/provider-architecture.md](docs/provider-architecture.md) | Extension model |
| [docs/providers/](docs/providers/) | Matrix + AWS/GCP/SaaS guides |
| [docs/adr/0001-provider-sdk.md](docs/adr/0001-provider-sdk.md) | SDK decision |
| [features/](features/) | Gherkin acceptance criteria |
| [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) | Conduct |

---

## Related ecosystem

Complementary (not replacements): [Prometheus](https://prometheus.io/), [OpenTelemetry](https://opentelemetry.io/), [Azure Monitor exporter / DCE](https://learn.microsoft.com/azure/azure-monitor/), [Yet-Another-CloudWatch-Exporter](https://github.com/prometheus-community/yet-another-cloudwatch-exporter), Kubernetes [kube-state-metrics](https://github.com/kubernetes/kube-state-metrics).

---

## GitHub discoverability (maintainers)

Suggested repository description (≤160 chars):

> Discover Kubernetes external dependencies and export provider-neutral Prometheus metrics (Golden Signals, RED, USE) without reading Secret values.

Suggested topics: `kubernetes`, `prometheus`, `opentelemetry`, `sre`, `observability`, `golden-signals`, `red-method`, `use-method`, `azure-monitor`, `cloudwatch`, `gcp-monitoring`, `dependency-discovery`, `exporter`, `platform-engineering`

Optional shorter name for discussion only (do not rename automatically): `k8s-dependency-metrics`.

---

## License and trademark

[MIT](LICENSE) © 2026 **Simplifi-ED** (SAS).  
**Omnivya®** is a registered trademark of Simplifi-ED.
