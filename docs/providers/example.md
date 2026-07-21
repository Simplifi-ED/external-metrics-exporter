# Example provider: `mockcloud`

Pedagogical adapter that demonstrates the full `provider.Adapter` chain **without cloud credentials**.

| Item | Value |
|------|--------|
| Package | [`internal/provider/mockcloud`](../../internal/provider/mockcloud) |
| Name | `mockcloud` |
| Match | hostnames under `*.mockcloud.test` / `mockcloud.test` |
| Enable in binary | `EME_ENABLE_MOCKCLOUD=1` |

## What it demonstrates

1. Hostname-based `Match` (never Secret values)
2. `DiscoverAccount` → stable account id
3. `FetchUsage` → request / error / latency / utilization / saturation style samples
4. `FetchLimits` → capacity limit rows
5. `FetchHealth` → status string (persistence into dependency health is still Experimental)
6. Injected `Client` with temporary and rate-limit errors
7. Table-driven unit tests

## Configuration

No YAML resource list. Opt-in via environment when starting the process:

```bash
EME_ENABLE_MOCKCLOUD=1 ./external-metrics-exporter -config config.example.yaml
```

In Kubernetes, set the same env on the Deployment if you want the demo adapter loaded.

Example endpoint hostname for discovery fixtures: `api.mockcloud.test`.

## Registering in code

```go
reg := provider.DefaultRegistry()
reg = provider.WithMockcloud(reg, mockcloud.New())
```

Or implement your own adapter and prepend it in `DefaultRegistry()` / `main`.

## Map to normalized metrics

Native usage names from the demo client are stored as metric samples. Normalization profiles and probes turn dependency evidence into `omnivya_dependency_*`. When adding a real provider, prefer metric names your normalize path already understands (see Azure Monitor + probe paths) rather than inventing new Prometheus series for dashboards.

## Tests

```bash
go test ./internal/provider/mockcloud/...
```

## Not a framework

Keep this package small. Copy patterns into `internal/provider/<yourprovider>/` — do not grow `mockcloud` into a mini-SDK.
