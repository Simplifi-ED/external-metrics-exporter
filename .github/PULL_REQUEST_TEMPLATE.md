## Summary

<!-- What changed and why -->

## Provider / metrics impact

- [ ] N/A
- [ ] Touches `provider.Adapter` / registry
- [ ] Touches `omnivya_dependency_*` or labels
- [ ] New cloud/SaaS backend

## Privacy

- [ ] No Secret values or credentials in the diff
- [ ] Errors/logs reviewed for token leakage

## Test plan

- [ ] `go test ./...`
- [ ] `go vet ./...`
- [ ] `bash scripts/check-docs.sh` (if docs changed)
- [ ] Kind: `bash test/kind/smoke-phase0.sh` and/or `SKIP_L1=1 bash test/kind/e2e-real.sh` (or reason skipped)

## Checklist

- [ ] Conventional Commit title
- [ ] Docs / provider matrix updated when behaviour changes
- [ ] Dashboards still valid for `omnivya_dependency_*` (or N/A)
