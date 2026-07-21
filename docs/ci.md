# GitHub Actions CI

Active workflow: [`.github/workflows/ci.yml`](../.github/workflows/ci.yml).

Template copy (kept in sync for docs): [`ci-github-actions.yml`](ci-github-actions.yml).

Jobs:

- `go vet` / `go test ./...`
- `bash scripts/check-docs.sh`
- Quick Start script path sanity checks

Local equivalent:

```bash
go vet ./...
go test ./...
bash scripts/check-docs.sh
```
