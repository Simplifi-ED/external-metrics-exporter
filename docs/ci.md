# GitHub Actions CI template

The live workflow file lives at [ci-github-actions.yml](ci-github-actions.yml).

To enable CI on GitHub, copy it to `.github/workflows/ci.yml` using an account/token with the **`workflow`** OAuth scope (fine-grained: “Workflows: Read and write”):

```bash
mkdir -p .github/workflows
cp docs/ci-github-actions.yml .github/workflows/ci.yml
git add .github/workflows/ci.yml
git commit -m "ci: enable GitHub Actions test and docs checks"
git push
```

Until that lands, run locally:

```bash
go test ./...
bash scripts/check-docs.sh
```
