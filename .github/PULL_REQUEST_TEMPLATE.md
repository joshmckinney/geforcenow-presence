## Summary

<!-- Briefly describe what this PR changes and why. -->

## Type of Change

- [ ] Bug fix (`bug`)
- [ ] New feature (`enhancement`)
- [ ] Documentation update (`documentation`)
- [ ] Translation / i18n update
- [ ] Build / CI / packaging change

## Checklist

- [ ] `gofmt -s -w .`
- [ ] `go vet ./...`
- [ ] `go test -race ./...`
- [ ] `make build`
- [ ] Updated all `lang/*.json` files (if user-facing strings were added/changed; verified by `TestLocaleFilesParity`)
- [ ] Kept `gnome-extension/` ↔ `internal/detector/` and `RPM-GPG-KEY-geforcenow-presence` ↔ `internal/updater/release-signing-key.asc` in sync (if touched; verified by `go test -race ./...`)
- [ ] Updated `README.md` / `docs/` (if behavior, CLI, or settings changed)
