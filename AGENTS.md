# AGENTS.md

Guidance for AI agents working in **external-metrics-exporter** (standalone Go module / GitHub repo).

This tree is **not** the Scalion AI Audit MVP. Do not apply parent-repo `scalion-audit` collector rules here except shared privacy instincts (no Secret values).

## Mission

Discover **external dependencies** of Kubernetes workloads, collect telemetry (probes, optional cloud APIs, passive ingest), **normalize** to provider-neutral Prometheus metrics (`omnivya_dependency_*` — Golden Signals / RED / USE), and export Prometheus + Query API.

Azure is the **first** cloud backend, not the product end state. AWS/GCP/SaaS are contribution targets.

Usable **without** Omnivya product deployments (MIT, own `go.mod`).

## Non-negotiables

1. **Never read** Kubernetes `Secret` `.data` / `.stringData`. Host / port / protocol / key-name hints only (`internal/privacy`).
2. **Do not rename** `omnivya_dependency_*` for dashboards — map natives into existing signals.
3. **No credentials** in git, fixtures, or committed YAML values.
4. **No source-code intelligence** (AST, SBOM, repo graphs) in this repo.
5. Prefer **global config** (`config.example.yaml`) over per-resource metric YAML.
6. Distinguish **Implemented / Experimental / Planned** honestly in docs — never invent support.

## Stack

- Go **1.26.x** (`go.mod`)
- SQLite store, Kubernetes client-go, Prometheus client, Azure SDK (when Azure enabled)
- Kind harness under `test/kind/` (macOS + Linux: `setup.sh`)
- No devenv requirement for this module; `go test ./...` is the default gate

## Layout (where to change what)

| Area | Path |
|------|------|
| Entrypoint / wiring | `cmd/external-metrics-exporter/main.go` |
| Config | `internal/config`, `config.example.yaml` |
| K8s discovery | `internal/k8s`, `internal/engine` |
| Privacy / connstrings | `internal/privacy` |
| Endpoint providers | `internal/provider` (`Adapter`, `Registry`, `DefaultRegistry`) |
| Example provider | `internal/provider/mockcloud` (`EME_ENABLE_MOCKCLOUD=1`) |
| Azure | `internal/azure/...` (inventory + Monitor — **outside** Adapter today) |
| Probe / normalize / health / quota | `internal/probe`, `internal/normalize`, `internal/health`, `internal/quota` |
| Export | `internal/export/prometheus`, `internal/export/otlp` |
| Spec / plan / Gherkin | `spec.md`, `PLAN.md`, `features/` (Godog **not** wired yet) |
| Provider docs / ADR / roadmap | `docs/provider-architecture.md`, `docs/adr/`, `docs/providers/`, `docs/roadmap.md` |

## Provider extension (critical)

- SaaS / hostname adapters: implement `provider.Adapter`, register in `DefaultRegistry()` or env-gated wiring (see mockcloud).
- Full cloud backends (AWS/GCP): expect **new packages** + jobs in `main`, similar to Azure — not only one Adapter file.
- Public `pkg/providersdk` is **not** frozen; see [docs/adr/0001-provider-sdk.md](docs/adr/0001-provider-sdk.md).
- Read [docs/provider-architecture.md](docs/provider-architecture.md) before large provider PRs.

## Status honesty (do not oversell)

| Tier | Examples |
|------|----------|
| Stable-ish | K8s discovery, probes, passive RED/rate-limit, normalize, Prom export, kind e2e |
| Beta | Azure inventory + Monitor live clients |
| Experimental | Stripe/GitHub domain matchers, mockcloud, OTLP, live Azure quotas (FakeProvider still in demos) |
| Planned | AWS/GCP collectors, Godog CI, versioned `pkg/` SDK |

## Commands

```bash
go test ./...
go vet ./...
bash scripts/check-docs.sh

bash test/kind/smoke-phase0.sh
SKIP_L1=1 bash test/kind/e2e-real.sh   # no cloud / limited egress
```

## Docs & contribution

- Humans: [README.md](README.md), [CONTRIBUTING.md](CONTRIBUTING.md)
- Agents: prefer editing docs only when behaviour or paths change; keep links valid (`scripts/check-docs.sh`).
- Commits: [Conventional Commits](https://www.conventionalcommits.org/); branch `feat/…`, `fix/…`, `docs/…`; PR to `main` — do not push straight to `main` unless explicitly asked.
- Trademark: Omnivya® / `omnivya_` prefix — MIT does not grant trademark rights (see LICENSE).

## Out of scope unless requested

- Rewriting Scalion audit collectors in the parent monorepo
- Claiming AWS/GCP support without code + tests
- Binary/WASM plugin systems (rejected in ADR 0001)
- Reading or storing secret material “for better discovery”
