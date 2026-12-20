# KubeRootTrace v0.1.0-rc.1

This candidate adds deterministic, read-only Kubernetes diagnostics, evidence groups, offline reports, sanitized snapshots and coverage-aware comparison. See [CHANGELOG.md](../CHANGELOG.md) for the release scope.

[PR #1](https://github.com/techie-ASK/kuberoottrace/pull/1) merged into `main` as `2896de4`. The candidate has no Git tag or published GitHub release.

## Package review

The packaging workflow builds amd64 and arm64 archives for Windows, Linux and macOS. It uses Go's pure-Go toolchain mode, embeds the requested version, and bundles the project license, README and dependency notices. The workflow attaches archives and checksums as build artifacts.

The [hosted packaging run for v0.1.0-rc.1](https://github.com/techie-ASK/kuberoottrace/actions/runs/50655842901) passed all six jobs at `2896de4`. All six downloaded archives matched their bundled SHA-256 checksums. Verification also confirmed each binary's target and embedded version, and the executable permissions on Unix binaries.

Local candidate archives are in `dist/`. All six archives passed contents, target and version verification. The latest recheck matched each archive against its individual checksum and the combined `dist/SHA256SUMS` manifest and confirmed Unix executable permissions. The Windows amd64 archive passed native CLI smoke tests. The other packages were cross-compiled and inspected.

From a development host with Bash, Go, GNU tar, gzip, sha256sum and zip or Python, run a target build from the repository root:

```sh
VERSION=v0.1.0-rc.1 TARGET_OS=linux TARGET_ARCH=amd64 bash scripts/package-release.sh
```

Check the archive against its adjacent checksum file in `dist/`. On Linux or macOS with GNU checksum tools available:

```sh
cd dist
sha256sum -c kuberoottrace_0.1.0-rc.1_linux_amd64.tar.gz.sha256
```

For the complete local set, run `sha256sum -c SHA256SUMS` from `dist/`.

## Completed verification

- The PR CI run for `00b33ba` passed formatting, vet, tests and builds on Windows, Ubuntu and macOS. Race tests passed on Ubuntu and macOS, and the Ubuntu dependency vulnerability scan passed. [Hosted CI results](https://github.com/techie-ASK/kuberoottrace/actions/runs/50634299345)
- The disposable Kind smoke test passed on Kubernetes v1.37.0. It verified findings for an unmatched Service selector and absent ready endpoints, then deleted the cluster.

## Remaining release validation

- Review and approve any tag or publication separately.

Check the [progress log](PROGRESS.md) for executed checks. Network findings derive from configuration, node capacity uses allocatable resources, and correlation remains an inference. Snapshots contain captured evidence and resource names that should be reviewed before sharing.

## Community feedback

After approval, invite reviewers to run the offline demo and the disposable Kind test. Ask for the candidate version, exact synthetic inputs, observed result and expected evidence for each report. Convert confirmed bugs into synthetic regression tests and use the [security policy](../SECURITY.md) for private disclosures.
