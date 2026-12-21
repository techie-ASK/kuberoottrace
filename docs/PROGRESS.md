# Progress

## Milestone 1 — Foundation complete

- Verified the repository at `E:\Saikrishna\kuberoottrace`, on `main` at `3ff4173`, tracking `origin/main` with the expected GitHub URL. Development uses Go 1.27.5, Cobra v1.10.2 and client-go v0.38.0.
- Implemented the command structure, explicit live scope, bounded read-only Pod collection, synthetic demo, two container status rules, and text and JSON reports.
- Formatting and vet passed on Windows amd64. No live clusters have been accessed. The CLI uses static kubeconfig authentication and direct HTTPS.
- The first vulnerability scan found [GO-2026-7051](https://pkg.go.dev/vuln/GO-2026-7051) reachable in `golang.org/x/net` v0.63.0. Updated to v0.64.0, ran `go mod tidy`, and rescanned with govulncheck v1.11.0. The second scan reported no vulnerabilities.
- The Windows host presented a different certificate on a loopback connection. Switched the synthetic test server to in-memory connections while retaining TLS verification and the kubeconfig CA.
- Windows amd64 passed `go mod tidy`, formatting, `go vet ./...`, `go test ./...`, and the coverage suite. Nine top-level tests and 24 subtests passed, with 74.1% statement coverage. The executable built, printed its version and help, and returned exit 1 with the expected two JSON demo findings.
- The default local race run stopped because cgo is disabled. A forced-cgo attempt also failed to build the race runtime. Hosted coverage was added in a later milestone.

## Milestone 2 — Pod and workload diagnostics complete

- Added pending and unschedulable checks, both image pull reasons, init failures, cumulative restarts, resource bounds, and sanitized readiness/liveness observations. Added Job, Deployment, StatefulSet and DaemonSet checks. All added API routes use GET and list only in the selected namespace.
- Windows amd64 passed formatting, tidy, vet, tests, and build. Thirteen top-level tests and 31 subtests passed, with 76.1% statement coverage. The demo emitted two findings and exited 1. Govulncheck reported no vulnerabilities.

## Milestone 3 — Network and DNS diagnostics complete

- Added Service, EndpointSlice, Ingress Service dependency, NetworkPolicy, and optional CoreDNS Deployment observations. Checks inspect configuration and status only and expose unavailable relationship sources as incomplete coverage.
- Windows amd64 passed formatting, tidy, vet, tests and build. Fifteen top-level tests and 31 subtests passed, with 78.3% statement coverage. Govulncheck reported no vulnerabilities.

## Milestone 4 — Storage and node diagnostics complete

- Added PVC binding, PV consistency, StorageClass availability, mount and NFS indicators, Node conditions, and scheduler constraint observations. Node, PV and StorageClass lists require `--cluster-scope`. Checks compare declared requests with allocatable capacity.
- Windows amd64 passed formatting, tidy, vet, tests and build. Seventeen top-level tests and 33 subtests passed, with 79.5% statement coverage. Govulncheck reported no vulnerabilities.

## Milestone 5 — Correlation complete

- Added possible-contributor groups with evidence references, affected resources, verified owner and endpoint relationships, and deduplicated recommendations. UIDs stay in memory.
- Windows amd64 passed formatting, tidy, vet, tests and build. Nineteen top-level tests and 33 subtests passed, with 81.5% statement coverage. Govulncheck reported no vulnerabilities.

## Milestone 6 — Reporting and offline analysis complete

- Added text and JSON summaries, CSV, offline HTML, XLSX with standard library dependencies, versioned sanitized snapshots, and coverage-aware comparison.
- Windows amd64 passed formatting, tidy, vet, tests and build. Twenty-four top-level tests and 33 subtests passed, with 82.2% statement coverage. Govulncheck reported no vulnerabilities.

## Milestone 7 — Security and reliability complete

- Verified projected data, GET-only routes, opt-in cluster scope, TLS rejection before credentials are sent, canceled requests, pagination limits, report escaping, and snapshot validation with synthetic fixtures.
- Windows amd64 passed formatting, tidy, vet, tests and build. Twenty-eight top-level tests and 37 subtests passed, with 82.9% statement coverage. Govulncheck reported no vulnerabilities.

## Milestone 8 — Testing and compatibility complete

- Native Windows amd64 suite passed. Windows, Linux and macOS amd64 and arm64 cross-builds passed with matching embedded GOOS and GOARCH.
- Both workflows passed actionlint v1.7.12 and both Bash scripts passed syntax checks. The matrix specifies Linux, Windows and macOS tests, macOS and Linux race runs, and a Linux vulnerability scan. Packaging targets amd64 and arm64 on all three OSes.
- Added a disposable Kind integration script. Local Kind prerequisites and a cgo-enabled race environment were unavailable. Hosted results appear below.

## Milestone 9 — Open-source documentation complete

- Added contributor and security policies, code of conduct, changelog, installation and troubleshooting guides, roadmap, issue and pull request templates, and a generated synthetic snapshot.
- Verified source installation into a temporary `GOBIN`, CLI version and help, capture, offline HTML replay, and identical-snapshot comparison on Windows.

## Milestone 10 — Release candidate prepared for review

- Prepared six local v0.1.0-rc.1 archives and `dist/SHA256SUMS`. Verified checksums, notices, target metadata, the embedded version string, and Unix executable permissions. Regenerated Unix packages after the initial Windows-produced archives dropped the execute bit.
- Ran the packaged Windows amd64 CLI for version, check help, demo JSON, offline HTML, CSV and XLSX, and identical-snapshot comparison. Linux and macOS artifacts were cross-compiled and inspected locally.
- Final review verified formatting, vet, the synthetic suite, module checksums, workflow lint, local documentation links, and the read-only request paths. The latest coverage run passed 28 top-level tests and 37 subtests at 82.9% statement coverage. Govulncheck reported no vulnerabilities.
- [PR #1](https://github.com/techie-ASK/kuberoottrace/pull/1) merged into `main` as `2896de4`. The release-candidate archives were kept as workflow artifacts.

## Hosted release-candidate verification

- The [initial PR run](https://github.com/techie-ASK/kuberoottrace/actions/runs/50632363775) failed the Windows formatting step. Commit `b5c5afd` pinned LF for Go source, module and shell files and made the formatting check list offending files.
- The [PR CI run for `00b33ba`](https://github.com/techie-ASK/kuberoottrace/actions/runs/50634299345) passed the format, vet, test and build matrix on Windows, Ubuntu and macOS. Race tests passed on Ubuntu and macOS, and the Ubuntu dependency vulnerability scan passed.
- The disposable Kind job passed against Kubernetes `v1.37.0`. It verified the unmatched Service selector and absent ready endpoints, then deleted the cluster. This validates the synthetic Service scenario on that server version.
- Merging PR #1 made the packaging workflow available on `main`. The [hosted packaging run for v0.1.0-rc.1](https://github.com/techie-ASK/kuberoottrace/actions/runs/50655842901) passed all six jobs at `2896de4`.
- Downloaded the six hosted archives for Windows, Linux and macOS on amd64 and arm64. Each archive matched its bundled SHA-256 checksum. The packaged binaries had the expected target and embedded version, and the Unix binaries had executable permissions.
- Rechecked the contents of all six existing local v0.1.0-rc.1 archives for Windows, Linux and macOS on amd64 and arm64. Each archive matched its individual checksum and the combined `dist/SHA256SUMS` manifest. Unix executables retained their execute permissions.

## Stable v0.1.0 released

- Published the [stable v0.1.0 release](https://github.com/techie-ASK/kuberoottrace/releases/tag/v0.1.0) on 2026-12-20. The `v0.1.0` tag points to `c784927`, which [passed CI on `main`](https://github.com/techie-ASK/kuberoottrace/actions/runs/50657182844).
- The [hosted packaging run](https://github.com/techie-ASK/kuberoottrace/actions/runs/50657773114) built six archives from `c784927` for Windows, Linux and macOS on AMD64 and ARM64. Each downloaded archive matched its bundled SHA-256 checksum and contained a binary for the expected target with the embedded `v0.1.0` version.
- Verified the digests of all twelve assets on the published release against the hosted files. The release contains six archives and six matching `.sha256` files.

## v0.2.0 milestone — Scope-safe snapshot comparison

- Snapshot v2 records an operator-assigned cluster ID for live captures, the DNS namespace, and the cluster-wide check setting. The primary namespace stays in the report. Snapshots omit kubeconfig contents, context names, and API endpoints.
- Comparison rejects different cluster IDs, namespaces, DNS namespaces, or cluster-wide settings before producing a diff. The existing rule-set checks and coverage uncertainty behavior still apply.
- `analyze` remains compatible with v1. Legacy live snapshots require recapture with `--cluster-id` before comparison. Synthetic demo snapshots remain comparable.
- On Windows amd64 with Go 1.27.5, formatting, `go mod tidy -diff`, vet, the CLI build, and `git diff --check` passed. The uncached Go suite passed 33 top-level tests and 49 subtests. Govulncheck reported no vulnerabilities. Local race testing requires cgo, which is disabled on this host. Hosted CI runs the race suite on Ubuntu and macOS.
