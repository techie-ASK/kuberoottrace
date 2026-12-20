# KubeRootTrace

- Read [docs/PROGRESS.md](docs/PROGRESS.md) before starting a milestone and update it after verification.
- Develop with the Go version in `go.mod`. Keep Kubernetes operations read-only and scoped to an explicit context and namespace.
- Use local fixtures or test servers for automated tests. Never run these tests against a real cluster.
- Keep evidence separate from inferred causes. Decode only needed fields and keep untrusted messages out of reports.
- Run formatting, vet, tests, and builds for each milestone. Record security scans and unavailable checks accurately.
- Keep Apache 2.0. Publishing, tags, merges, and direct pushes to main require explicit approval.
