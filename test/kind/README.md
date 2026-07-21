# kind test environment (macOS + Linux)

This folder provides a local Kubernetes environment to validate the exporter.

## Prerequisites

- **Rancher Desktop** or **Docker Desktop** running (`docker info` must succeed)
- `kind`
- `kubectl`
- `curl`

Default cluster image: **Kubernetes 1.36.1** (`kindest/node:v1.36.1`, digest-pinned in `kind-config.yaml`).

Use **1.35.5** instead:

```bash
K8S_NODE_IMAGE='kindest/node:v1.35.5@sha256:ce977ae6d65918d0b58a5f8b5e940429c2ce42fa3a5619ec2bbc60b949c0ac95' \
  bash test/kind/setup.sh
```

If you already have a cluster on an older image (e.g. v1.32.x), recreate it:

```bash
bash test/kind/teardown.sh
bash test/kind/setup.sh
```

Install (macOS Homebrew example; on Linux use your package manager or `go install`):

```bash
go install sigs.k8s.io/kind@v0.32.0
# macOS:
# /opt/homebrew/bin/brew install kind kubectl
```

Ensure `~/go/bin` is on your PATH if you installed kind with Go:

```bash
export PATH="$HOME/go/bin:$PATH"
kind version   # must be v0.32.0+ for Kubernetes 1.36
```

Scripts auto-prepend common paths: `~/go/bin`, `~/.rd/bin`, `/opt/homebrew/bin`.

`test/kind/setup-macos.sh` remains a thin wrapper around `setup.sh` for older docs.

### Troubleshooting

**`ERROR: unknown containerd config version: 4`**

Your kind CLI is older than the node image. Upgrade:

```bash
go install sigs.k8s.io/kind@v0.32.0
export PATH="$HOME/go/bin:$PATH"
kind version
bash test/kind/smoke-phase0.sh
```

**`curl: (7) Failed to connect ... 18080`**

The smoke script tears down its temporary port-forward when it exits.
Start a lasting forward, then curl:

```bash
bash test/kind/port-forward.sh
```

Opens (when `observability` ns exists):

| Port | Target |
|------|--------|
| `18080` | Exporter API |
| `19090` | Exporter `/metrics` |
| `13000` | Grafana (`admin`/`admin`) |
| `18428` | VictoriaMetrics |

Exporter only: `WITH_OBS=0 bash test/kind/port-forward.sh`  
Force obs: `WITH_OBS=1 bash test/kind/port-forward.sh`

Ctrl-C stops all forwards.

Quote URLs in zsh (`?` is a glob otherwise).
## Create cluster

```bash
bash test/kind/setup.sh
```

Optional custom name:

```bash
CLUSTER_NAME=observer-dev bash test/kind/setup.sh
```

## Verify

```bash
kubectl config use-context kind-external-metrics-exporter
kubectl get ns
```

## Phase 0 smoke test

Builds the local image, loads it into kind, deploys the app, and verifies:

- `GET /healthz`
- `GET /readyz`
- `GET /v1/health`
- `GET /metrics` contains `omnivya_config_loaded` and `omnivya_store_up`

```bash
bash test/kind/smoke-phase0.sh
```

The smoke script tears down its temporary port-forward when it exits.
To query the API afterwards, start a lasting forward:

```bash
bash test/kind/port-forward.sh
```

In another terminal:

```bash
curl "http://127.0.0.1:18080/v1/workloads?tenantId=default"
curl "http://127.0.0.1:18080/v1/health"
curl "http://127.0.0.1:19090/metrics"
```

## Phase 2 runtime events (DNS + flows)

After smoke + port-forward, post sample events for the exporter pod:

```bash
bash test/kind/post-runtime-events.sh
```

Then inspect dependencies (replace workload id):

```bash
curl "http://127.0.0.1:18080/v1/workloads/<workload-id>/dependencies"
```

Ingest API:

```text
POST /v1/runtime/events
{
  "dns": [{"namespace":"...","pod":"...","hostname":"service.example.com","ips":["10.0.10.12"]}],
  "flows": [{"namespace":"...","pod":"...","dstIp":"10.0.10.12","dstPort":443,"protocol":"tcp"}]
}
```

## E2E real dependencies (3 levels)

Validates discovery → probe → `omnivya_dependency_*` against **real** reachability:

| Level | What | Hosts |
|-------|------|--------|
| L1 | Public internet | `api.github.com`, `httpbin.org` |
| L2 | In-cluster HTTP mocks + CoreDNS | `api.mock-payments.example`, `api.mock-ratelimit.example` (rate-limit headers) |
| L3 | In-cluster Postgres/Redis + Azure-like FQDNs + standard DB URLs | `e2e-pg…`, `e2e-cache…`, plus `mongo`/`mysql`/`sqlserver`/`amqp` from ConfigMap connection strings |

```bash
bash test/kind/e2e-real.sh
# offline / no egress:
SKIP_L1=1 bash test/kind/e2e-real.sh
```

Artifacts:

- `test/kind/manifests/e2e-real-deps.yaml` — backends + `shop-api` consumer
- `test/kind/patch-coredns-e2e.sh` — maps FQDNs → Service ClusterIPs
- `test/kind/e2e-real.sh` — orchestrator + assertions

Tear down: `kubectl delete ns e2e-real` (recreate cluster or re-run patch to refresh CoreDNS hosts).

## Demo apps (fake use cases)

Deploy fake workloads with Azure/SaaS declared deps, then seed runtime DNS/flows + provider telemetry:

```bash
bash test/kind/seed-demo.sh
```

Creates namespace `demo-apps` with:

- `checkout-api` — Stripe, GitHub, vendor HTTPS, Service Bus, Key Vault, Azure PG/Redis/Blob via env + ConfigMap; Secret refs (metadata only); Workload Identity annotation
- `cache-worker` — Redis-only declared + runtime evidence
- `stripe-reconciler` CronJob (suspended) — `files.stripe.com`

With `providers.external.probe.enabled=true`, the exporter **actively probes** discovered HTTPS/TCP endpoints (HEAD/GET or TCP dial) and publishes `omnivya_dependency_*` from those samples — no SaaS API keys required.

Then open Grafana (if observability is up) or inspect:

```bash
curl "http://127.0.0.1:18080/v1/workloads?tenantId=default"
curl "http://127.0.0.1:19090/metrics" | grep omnivya_dependency_
```

## Observability (VictoriaMetrics + Grafana)


Minimal local stack to verify scrape + dashboards:

| Component | Image |
|-----------|--------|
| Grafana | `grafana/grafana:13.1.0` |
| VictoriaMetrics | `victoriametrics/victoria-metrics:v1.147.0` |

```bash
bash test/kind/deploy-observability.sh
```

Then open:

- Grafana: http://127.0.0.1:13000 (`admin` / `admin`, anonymous Viewer)
- Dashboard: http://127.0.0.1:13000/d/eme-observer (Golden Signals / RED / USE)
- Source: `test/kind/dashboards/omnivya-dependency-sre.json`
- VictoriaMetrics: http://127.0.0.1:18428

The script seeds a Stripe passive RED + rate-limit sample so Grafana shows quota series quickly.

To generate moving series for ~3 minutes (waves + error bursts + quota drain):

```bash
bash test/kind/stress-telemetry.sh
# optional: DURATION_SEC=300 INTERVAL_SEC=5 bash test/kind/stress-telemetry.sh
```

Prometheus scrape is the path used in kind. OTLP stays off here (exporter emits JSON today; VictoriaMetrics expects OTLP/protobuf).

## Delete cluster

```bash
bash test/kind/teardown.sh
```
