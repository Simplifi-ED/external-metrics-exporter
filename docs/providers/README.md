# Providers matrix

Statuses are justified by code and tests in this repository.  
**Stable** means used on the kind demo path with unit coverage.  
**Planned** means docs only — not implemented.

| Provider | Discovery | Metrics | Quotas | Health | Authentication | Status | Maintainer | Contribution |
|----------|-----------|---------|--------|--------|----------------|--------|------------|--------------|
| Generic HTTPS/TCP | Hostname/port from K8s + runtime | Active probes → normalize | — | Via probe/signals | None | **Stable** | Simplifi-ED | [saas guide](saas-provider-guide.md) |
| Passive RED | Ingest API | Request/error/latency samples | — | Downstream health eng | Caller network | **Stable** | Simplifi-ED | `POST /v1/providers/passive-red` |
| Rate-limit headers | Ingest API | Quota remaining style signals | Partial | — | Caller network | **Stable** | Simplifi-ED | `POST /v1/providers/rate-limit` |
| Azure Resource Graph / inventory | Cloud inventory jobs | — | — | — | Azure identity | **Beta** | Simplifi-ED | `internal/azure/inventory` |
| Azure Monitor | Linked resources | Monitor samples → normalize | Incomplete (fake quota in demos) | Signal-based | Workload Identity / azidentity | **Beta** | Simplifi-ED | `internal/azure/monitor` |
| Stripe / GitHub domain match | Hostname allowlist | Optional mock usage only | Caps declared | Adapter FetchHealth Experimental | None live | **Experimental** | Help wanted | [saas guide](saas-provider-guide.md) |
| mockcloud (example) | `*.mockcloud.test` | Demo usage/limits | Demo limits | Demo status | None | **Experimental** (opt-in) | Simplifi-ED | [example.md](example.md) |
| AWS | — | — | — | — | IRSA (proposed) | **Planned** · Help wanted | — | [aws-contribution-guide.md](aws-contribution-guide.md) |
| GCP | — | — | — | — | WIF (proposed) | **Planned** · Help wanted | — | [gcp-contribution-guide.md](gcp-contribution-guide.md) |
| SaaS custom adapters | Domain / hostname | API or probe | Vendor limits | Optional | Optional | **Help wanted** | — | [saas-provider-guide.md](saas-provider-guide.md) |

## Status legend

- **Stable** — default path; covered by unit and/or kind tests  
- **Beta** — implemented against real SDKs; expect gaps (quotas, edge SKUs)  
- **Experimental** — partial wiring; do not rely on for production SLOs alone  
- **Planned** — design only  
- **Help wanted** — maintainers want external owners  

Open tracking issues with labels `provider/aws`, `provider/gcp`, `provider/saas` as needed (create if missing).
