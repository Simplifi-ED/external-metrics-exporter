# SaaS provider guide

How to integrate a SaaS that **lacks** a full cloud inventory API. Shared contract: [provider-architecture.md](../provider-architecture.md). Reference implementation patterns: [`KnownDomainAdapter`](../../internal/provider/generic.go), [`mockcloud`](example.md).

## Discovery without inventory

1. **Hostname + protocol** from Kubernetes declared deps and runtime DNS/flow evidence
2. Optional **domain allowlists** (Stripe/GitHub style) via `Adapter.Match`
3. **Do not** parse Secret passwords; connection-string parsers already strip to host/port

## Telemetry sources (pick what exists)

| Source | Status in this repo | Notes |
|--------|---------------------|-------|
| Active HTTPS/TCP probes | Implemented | `internal/probe` — works without SaaS API keys |
| Passive RED ingest | Implemented | `POST /v1/providers/passive-red` |
| Rate-limit headers | Implemented | `POST /v1/providers/rate-limit` |
| Provider Admin API | Experimental / per-adapter | Requires credentials + backoff |
| Domain matcher only | Experimental | Stripe/GitHub today — identity, not live usage |

## Without credentials

Expected behaviour:

- Still **match** and label the dependency (`provider=stripe`, etc.)
- Still **probe** if HTTPS/TCP probe enabled
- Skip `FetchUsage` / API calls when caps or config say unavailable
- Never fail the whole process because one SaaS API is down

## Auth (optional)

If you add API collection:

- Prefer short-lived tokens from a mounted projected volume or external secret store **outside** this repo’s collectors
- Config should reference secret *names* / env var *names*, not values in YAML committed to git
- Redact errors through the privacy gate

## Rate limits, cache, backoff

- Honor `Retry-After` / vendor headers (ingest path already accepts rate-limit signals)
- Cache account metadata; bound collection concurrency (`providers.external.probe.maxConcurrent`)
- Use temporary vs permanent errors (see `mockcloud.ErrTemporary`, `ErrRateLimited`)

## Normalization

Map vendor metrics into samples that become:

`omnivya_dependency_requests_total|errors_total|latency_seconds|…|quota_remaining_ratio|health`

## Tests

- `net/http/httptest` mock servers for vendor APIs
- Table-driven `Match` cases
- No live API keys in CI

## Privacy

- No request/response bodies with PII in logs
- No Authorization header values in errors
- No Secret `.data` reads
