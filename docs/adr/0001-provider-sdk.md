# ADR 0001 — Provider SDK shape

**Status:** Accepted  
**Date:** 2026-07-21  
**Deciders:** maintainers (Simplifi-ED / Omnivya)

## Context

Contributors want to add AWS, GCP, and SaaS providers without copying `internal/azure` or changing Prometheus dashboards. Today the only extension contract is `provider.Adapter` in [`internal/provider/adapter.go`](../../internal/provider/adapter.go), registered in `DefaultRegistry()`. There is no `pkg/`, no plugin loader, and Azure inventory/Monitor live outside that interface.

We need a **minimal, idiomatic SDK** that:

- keeps `omnivya_dependency_*` provider-neutral;
- allows unit tests without real cloud accounts;
- avoids premature abstraction and binary/WASM plugin complexity.

## Options considered

| # | Approach | Pros | Cons |
|---|----------|------|------|
| 1 | Single fat interface (current `Adapter`) | Simple; already in tree; matches `features/35-*.feature` | Every adapter stubs unused methods; hard to evolve one capability |
| 2 | Interfaces by capability (`Matcher`, `UsageCollector`, …) | Small surfaces; clear optional features | More types; composition boilerplate |
| 3 | In-tree registry (`DefaultRegistry`) | Zero deploy complexity; reviewable PRs | Contributors must edit Go registration |
| 4 | External binary plugins (gRPC/RPC) | Strong isolation | Ops burden, versioning, security surface — far beyond current MVP |
| 5 | WASM plugins | Sandboxing | Tooling immature for our Go/Azure SDK needs |

## Decision

**Combine (2) + (3), evolve from (1):**

1. Keep **`provider.Adapter`** as the **stable in-tree contract** for endpoint-matched external/SaaS providers (Match → DiscoverAccount → FetchUsage / FetchLimits / FetchHealth).
2. Keep **in-tree Go registration** via `provider.Registry` / `DefaultRegistry()` — no out-of-process plugins.
3. Treat **Azure Resource Graph / Azure Monitor** as the first **cloud inventory+metrics backend** (`internal/azure/...`), not as the only provider model. Future AWS/GCP backends should mirror Azure’s discover→sample→normalize path and emit the same normalized signals — ideally behind shared collector interfaces once a second cloud lands.
4. **Do not** introduce `pkg/providersdk` or WASM/binary plugins until at least one non-Azure cloud backend proves the seams. Document the current package as the SDK for contributors.
5. Add a pedagogical **`mockcloud`** adapter under `internal/provider/mockcloud` that exercises the full Adapter path without network credentials.

### Capability matrix (Adapter)

| Capability flag | Method | Required for Stable SaaS adapter? |
|-----------------|--------|-----------------------------------|
| `Match` | `Match` | Yes |
| `DiscoverAccount` | `DiscoverAccount` | Yes if provider has account identity |
| `FetchUsage` | `FetchUsage` | Yes for RED-ish usage |
| `FetchLimits` / `Quota` | `FetchLimits` | Optional |
| `FetchHealth` | `FetchHealth` | Optional (note: persistence of FetchHealth is still Experimental) |

Optional **future** split (not implemented yet):

```go
type Matcher interface { Name() string; Match(ctx context.Context, ep model.Endpoint) (bool, error) }
type AccountDiscoverer interface { DiscoverAccount(ctx context.Context, ep model.Endpoint) (*Account, error) }
type UsageFetcher interface { FetchUsage(ctx context.Context, a Account) ([]UsageMetric, error) }
// ...
```

Cloud backends (Azure today) remain separate packages until a shared `CloudInventory` / `MetricSource` interface is justified by a second implementation.

## Consequences

**Positive**

- Contributors have one place to look: `internal/provider`.
- Dashboards stay on `omnivya_dependency_*` regardless of provider.
- Tests can inject fake adapters (see `KnownDomainAdapter.SetMockData`, `mockcloud`).

**Negative / gaps (honest)**

- Adding AWS still requires new packages under `internal/` plus wiring in `cmd/.../main.go` for inventory/Monitor-like collectors — **not** only an Adapter.
- `FetchHealth` from adapters is not fully persisted into dependency health today (Experimental).
- Stripe/GitHub adapters are domain matchers only — no live SaaS APIs.
- Azure quotas in `main` currently use `quota.FakeProvider` unless replaced — live Azure quota APIs are not production-complete.
- No public `pkg/` module boundary yet; breaking renames inside `internal/provider` remain possible until a tagged SDK.

## Exit criteria for a future `pkg/providersdk`

- Second cloud backend (AWS or GCP) shares normalization without Azure imports.
- Adapter + cloud collector interfaces freeze for one minor release.
- Example provider builds against `pkg/providersdk` only.

## References

- Spec §35 — provider adapter contract (`spec.md`, `features/35-provider-adapter-contract.feature`)
- [`docs/provider-architecture.md`](../provider-architecture.md)
- [`docs/providers/example.md`](../providers/example.md)
