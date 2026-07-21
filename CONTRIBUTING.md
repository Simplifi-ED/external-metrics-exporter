# Contributing

Thanks for contributing to **external-metrics-exporter**.  
By participating, you agree to the [Code of Conduct](CODE_OF_CONDUCT.md).

## Prerequisites

- Go **1.26.x** (see `go.mod`)
- Docker or Rancher Desktop
- `kind` (v0.32+), `kubectl`, `curl`, `python3` for cluster tests

## Installation

```bash
git clone https://github.com/Simplifi-ED/external-metrics-exporter.git
cd external-metrics-exporter
go test ./...
```

## Architecture (quick)

```text
discover (k8s / runtime / azure) → collect (probe / monitor / adapter)
  → normalize (RED / USE / Golden) → health / quota → Prometheus + API
```

Extension contract: [`provider.Adapter`](internal/provider/adapter.go).  
Docs: [docs/provider-architecture.md](docs/provider-architecture.md), [ADR 0001](docs/adr/0001-provider-sdk.md).

## Build

```bash
go build -o bin/external-metrics-exporter ./cmd/external-metrics-exporter
```

## Test

```bash
go test ./...
bash scripts/check-docs.sh
```

### Kind

```bash
bash test/kind/setup.sh
bash test/kind/smoke-phase0.sh
SKIP_L1=1 bash test/kind/e2e-real.sh
```

Details: [test/kind/README.md](test/kind/README.md).

## Lint

No separate linter binary is mandated yet. Keep `gofmt` / `go test` clean. Prefer `go vet ./...` before PR:

```bash
gofmt -w .
go vet ./...
```

## Go conventions

- Standard layout under `internal/`
- `context.Context` on I/O and provider methods
- Table-driven tests
- No credentials in fixtures
- Conventional Commits (see below)

## Provider structure

| Piece | Where |
|-------|--------|
| SaaS / endpoint adapter | `internal/provider/<name>/` |
| Register | `DefaultRegistry()` or env-gated in `main` |
| Cloud inventory + metrics | `internal/<cloud>/...` + scheduler in `cmd/.../main.go` |
| Example | `internal/provider/mockcloud` + [docs/providers/example.md](docs/providers/example.md) |

### Your first provider contribution

| Level | Scope | Example |
|-------|--------|---------|
| **Good first issue** | Docs, Match edge case, label cardinality fix, mockcloud test | Issues labeled `good-first-issue` |
| **Provider capability** | Quotas, health mapping, one metric family | `help-wanted` + `metrics-contract` |
| **Complete provider** | Full AWS/GCP vertical or deep SaaS API | Follow AWS/GCP/SaaS guides; claim issue first |

## Metrics rules

- Emit evidence that becomes **`omnivya_dependency_*`**
- Do not add provider-specific Prom names for the shared SRE dashboard
- Prefer existing normalize profiles

## Prometheus label rules

- Keep labels low-cardinality (`tenant_id`, `dependency_id`, `workload`, …)
- Do not label with pod UIDs, raw URLs with tokens, or unbounded ARM paths
- Respect `cardinality.*` config budgets

## Security / privacy

1. Never read Secret `.data` / `.stringData`
2. Never commit API keys, connection strings with passwords, or `.env` secrets
3. Redact errors; no Authorization headers in logs
4. Sensitive reports: **etienne@omnivya.fr**

## Documentation

- User-facing behaviour → `spec.md` / `features/` / README
- Providers → `docs/providers/`
- Architecture → `docs/provider-architecture.md`
- Update Grafana JSON under `test/kind/dashboards/` only when signals change meaningfully

## Conventional Commits

```text
feat: ...
fix: ...
docs: ...
test: ...
chore: ...
refactor: ...
```

## Pull requests

1. Branch from `main`: `fix/…`, `feat/…`, `docs/…`
2. Keep PRs focused
3. Fill the PR template
4. Link issues / Gherkin IDs when relevant

### Validation criteria

- [ ] `go test ./...` passes
- [ ] `go vet ./...` clean
- [ ] `bash scripts/check-docs.sh` passes when docs/links change
- [ ] No secrets in the diff
- [ ] Metrics/labels reviewed for cardinality
- [ ] Provider matrix / docs updated if behaviour changes
- [ ] Kind smoke or e2e when touching discovery/export (if you can run Docker)

### Claiming an issue

Comment on the issue that you are taking it. Prefer issues labeled `good-first-issue` or `help-wanted`. For AWS/GCP, open a design issue before a huge PR.

### Breaking changes

- Renaming `omnivya_dependency_*` requires maintainer approval and migration notes
- Changing `Adapter` method signatures is a Go breaking change — prefer capability flags first
- Document breaks in the PR and ROADMAP notes

## PR checklist (copy into description)

```markdown
- [ ] What / why summarized
- [ ] Tests added or updated
- [ ] `go test ./...`
- [ ] Privacy: no Secret values / credentials
- [ ] Metrics stay on omnivya_dependency_* (or N/A)
- [ ] Docs / matrix updated (or N/A)
- [ ] Kind verified (or reason skipped)
```
