#!/usr/bin/env bash
# Validate documentation coherence (paths, required provider docs, basic link targets).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"
fail=0

need() {
  local f="$1"
  if [[ ! -e "$f" ]]; then
    echo "MISSING: $f" >&2
    fail=$((fail + 1))
  fi
}

echo "==> required docs"
need README.md
need AGENTS.md
need CONTRIBUTING.md
need CODE_OF_CONDUCT.md
need LICENSE
need spec.md
need PLAN.md
need config.example.yaml
need docs/provider-architecture.md
need docs/adr/0001-provider-sdk.md
need docs/roadmap.md
need docs/providers/README.md
need docs/providers/example.md
need docs/providers/aws-contribution-guide.md
need docs/providers/gcp-contribution-guide.md
need docs/providers/saas-provider-guide.md
need docs/images/grafana-dependency-sre.jpeg
need internal/provider/adapter.go
need internal/provider/mockcloud/adapter.go
need test/kind/setup.sh
need test/kind/smoke-phase0.sh
need test/kind/e2e-real.sh
need test/kind/teardown.sh
need test/kind/deploy-observability.sh
need test/kind/port-forward.sh
need test/kind/dashboards/omnivya-dependency-sre.json
need docs/ci-github-actions.yml
need .github/workflows/ci.yml
need .github/PULL_REQUEST_TEMPLATE.md

echo "==> README must reference provider contribution path"
grep -q 'Contribute a provider' README.md || { echo "README missing Contribute a provider"; fail=$((fail + 1)); }
grep -q 'docs/provider-architecture.md' README.md || { echo "README missing provider-architecture link"; fail=$((fail + 1)); }
grep -q 'omnivya_dependency_' README.md || { echo "README missing metric contract"; fail=$((fail + 1)); }
grep -q 'Never reads Kubernetes Secret' README.md || grep -q 'never reads Kubernetes Secret' README.md || \
  grep -q 'Never read Kubernetes' README.md || { echo "README missing Secret privacy guarantee"; fail=$((fail + 1)); }

echo "==> scripts referenced by Quick Start must be executable paths"
for s in test/kind/smoke-phase0.sh test/kind/e2e-real.sh test/kind/setup.sh test/kind/teardown.sh \
         test/kind/deploy-observability.sh test/kind/port-forward.sh scripts/check-docs.sh; do
  need "$s"
  [[ -x "$s" ]] || chmod +x "$s"
done

echo "==> markdown relative targets from README (sampled)"
# Extract markdown links to local files: ](path) without http
while IFS= read -r link; do
  link="${link#*(}"
  link="${link%)*}"
  link="${link%%#*}"
  [[ -z "$link" || "$link" == http* || "$link" == mailto:* ]] && continue
  if [[ ! -e "$link" ]]; then
    echo "BROKEN README LINK: $link" >&2
    fail=$((fail + 1))
  fi
done < <(grep -oE '\]\([^)]+\)' README.md | sed 's/](//;s/)$//' || true)

echo "==> Mermaid fences balanced in key docs"
for f in README.md docs/provider-architecture.md; do
  opens=$(grep -c '^```mermaid' "$f" || true)
  closes=$(grep -c '^```$' "$f" || true)
  # weak check: at least as many closes as mermaid opens (other fences exist)
  if [[ "$opens" -gt 0 && "$closes" -lt "$opens" ]]; then
    echo "Mermaid fence issue in $f (opens=$opens closes=$closes)" >&2
    fail=$((fail + 1))
  fi
done

echo "==> config.example.yaml parses as YAML keys we document"
grep -q 'privacy:' config.example.yaml
grep -q 'providers:' config.example.yaml
grep -q 'prometheus:' config.example.yaml

if [[ "$fail" -ne 0 ]]; then
  echo "check-docs failed: $fail issue(s)" >&2
  exit 1
fi
echo "check-docs OK"
