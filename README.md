# External Metrics Exporter

Privacy-first Kubernetes **external dependency observer**.

Discovers SaaS APIs, databases, caches, messaging, and cloud (Azure) dependencies used by workloads, then exposes normalized **RED / USE / Golden Signals** for Prometheus (and optional OTLP).

## Highlights

- Declared deps from env / ConfigMaps (connection strings); Secret **values are never read**
- Active HTTPS/TCP probes and passive provider telemetry
- Health evaluation, quotas / rate-limits, blast-radius query API
- Kind e2e harness with VictoriaMetrics + Grafana SRE dashboard

## Quick start (local kind)

```bash
bash test/kind/setup-macos.sh
bash test/kind/smoke-phase0.sh
bash test/kind/e2e-real.sh
bash test/kind/deploy-observability.sh
```

See [test/kind/README.md](test/kind/README.md).

## Docs

- [spec.md](spec.md) — product / behaviour spec
- [PLAN.md](PLAN.md) — implementation plan
- [features/](features/) — Gherkin acceptance criteria
- [config.example.yaml](config.example.yaml) — configuration reference

## License

MIT — see [LICENSE](LICENSE).
