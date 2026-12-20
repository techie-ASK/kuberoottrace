# Contributing to KubeRootTrace

Start with [the architecture](docs/ARCHITECTURE.md), [security model](docs/SECURITY_MODEL.md) and [progress log](docs/PROGRESS.md).

For a bug, include the CLI version, operating system, relevant command flags, expected behavior and a synthetic reproducer. Remove kubeconfig, tokens, labels with internal information, resource names and production payloads from public reports.

For a rule, explain the observed Kubernetes fields, the evidence required to make a finding, and what remains unknown. Add synthetic positive and negative fixtures and include denied, incomplete or stale cases when they affect the result. Collect only the fields the rule uses.

Run the following from the repository root using the Go version in `go.mod`.

```sh
go mod tidy
gofmt -w cmd internal
go vet ./...
go test ./...
go build ./cmd/kuberoottrace
```

Use `go test -race ./...` on a supported host with a C compiler. The optional [Kind smoke test](docs/TROUBLESHOOTING.md#disposable-kind-smoke-test) provisions its own local cluster. The ordinary Go suite uses synthetic data and in-memory HTTP fixtures.

Open a pull request with the verification results and list checks that could not run. Keep contributions compatible with the [Apache License 2.0](LICENSE).
