# KubeRootTrace

Trace the cause. Restore confidence.

KubeRootTrace inspects Kubernetes status for evidence of common failures. It reports the affected resource, the observed status, possible causes, and what to investigate next.

## Download v0.1.0

| Platform | Architecture | Archive | Checksum |
| --- | --- | --- | --- |
| Windows | AMD64 | [ZIP](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_windows_amd64.zip) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_windows_amd64.zip.sha256) |
| Windows | ARM64 | [ZIP](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_windows_arm64.zip) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_windows_arm64.zip.sha256) |
| Linux | AMD64 | [TAR.GZ](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_linux_amd64.tar.gz) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_linux_amd64.tar.gz.sha256) |
| Linux | ARM64 | [TAR.GZ](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_linux_arm64.tar.gz) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_linux_arm64.tar.gz.sha256) |
| macOS | AMD64 | [TAR.GZ](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_darwin_amd64.tar.gz) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_darwin_amd64.tar.gz.sha256) |
| macOS | ARM64 | [TAR.GZ](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_darwin_arm64.tar.gz) | [SHA-256](https://github.com/techie-ASK/kuberoottrace/releases/download/v0.1.0/kuberoottrace_0.1.0_darwin_arm64.tar.gz.sha256) |

Verify the archive against its matching SHA-256 file before extracting. See the [release page](https://github.com/techie-ASK/kuberoottrace/releases/tag/v0.1.0) for release notes.

## What it checks

- Pod checks cover crash loops, current or previous OOM kills, scheduling, image pulls, init exits, repeated restarts, and CPU and memory request/limit inconsistencies.
- Readiness and liveness findings use recognized Kubernetes Event summaries matched to the current Pod UID. The event records a failure at some point in its retention window.
- Workload checks cover Jobs, Deployment replica availability and rollout deadlines, StatefulSet readiness, and DaemonSet readiness. Pending Pods and incomplete Jobs may be in normal transitional states.
- Network checks cover Service selectors and ready endpoints, declared ports, EndpointSlice associations, Ingress Service dependencies, and NetworkPolicies with empty ingress or egress rule sets. Findings describe Kubernetes configuration and status. The CLI performs no application TCP or DNS reachability tests.
- Storage checks cover PVC binding and volume failure events, including NFS indicators. With cluster-wide reads enabled, the CLI also checks PV references, named StorageClasses, Node readiness and pressure, and selected Pod placement constraints.
- Correlation groups show possible contributors when related resources also have findings. They include observed relationships and evidence references. A relationship or group does not confirm causation.

## Quick start

Extract the archive and run `./kuberoottrace demo` on Linux or macOS, or `.\kuberoottrace.exe demo` in PowerShell on Windows. The demo works offline and uses a synthetic Pod. It returns exit `1` because it reports a crash loop and a previous out-of-memory termination. For source builds, see the [installation guide](docs/INSTALLATION.md).

![Offline terminal demo showing CrashLoopBackOff and OOMKilled findings for a synthetic Pod](docs/images/terminal-demo.png)

For a live check, select a context and namespace explicitly. Full coverage requires the namespace list permissions in the [RBAC example](examples/rbac/namespace.yaml). The report includes findings gathered from available data when other sources are denied or unavailable.

```sh
./kuberoottrace check --context staging --namespace my-app --timeout 30s --output json
```

To add a CoreDNS Deployment availability check, pass `--dns-namespace kube-system` if that is the cluster's DNS namespace. This lists only the Deployment named `coredns` and requires [separate permission](examples/rbac/dns.yaml) in the namespace you select.

Use `--cluster-scope` to add Node, PV and StorageClass reads with the [optional cluster Role](examples/rbac/cluster.yaml). Capacity findings compare CPU and memory requests with reported allocatable capacity. The CLI does not collect utilization metrics.

The exit codes are `0` for a completed check with no findings, `1` for a completed check with findings, and `2` for invalid invocation, an operational error, or incomplete coverage. The synthetic demo returns `1`. A completed check covers the registered rules only.

## Reports and snapshots

`check`, `demo` and `analyze` can write text, JSON, CSV, self-contained HTML and XLSX to stdout. Use a shell that preserves binary stdout for XLSX, such as PowerShell 7.4 or newer.

```sh
./kuberoottrace demo --snapshot-out demo.json
./kuberoottrace analyze demo.json -o html > report.html
./kuberoottrace analyze demo.json -o xlsx > report.xlsx
./kuberoottrace compare demo.json demo.json -o json
```

Snapshots store sanitized findings, relationships and check coverage. Offline analysis renders that captured evidence without querying Kubernetes. To capture a live snapshot, pass a stable, non-sensitive cluster identifier with `--cluster-id`.

```sh
./kuberoottrace check --context staging --namespace my-app --cluster-id 8e54f6a1-537b-43d6-a66a-108faad23bf3 --snapshot-out staging.json
```

Assign a different ID to each cluster and to any cluster recreated in its place. Reuse the ID for captures of the same cluster even when its kubeconfig context name changes. The ID is an operator assertion. Use a generated identifier and keep credentials and endpoints out of it.

Comparison requires the same capture mode, namespace and rule set. Live captures must also declare the same cluster ID, DNS namespace and cluster-wide check setting. `analyze` still reads v1 snapshots. Comparing v1 live snapshots requires recapturing them because they lack cluster and scope metadata. A disappeared observation remains uncertain when its later check lacked coverage. A comparison returns exit `0` if unchanged, `1` if it shows changes, or `2` on incompatible scope or other errors. Snapshot paths must name new files.

You can render the [included synthetic snapshot](examples/demo.snapshot.json) with `kuberoottrace analyze examples/demo.snapshot.json -o html`.

![Findings section of the offline HTML report, showing observed evidence, probable causes, and next steps for the synthetic Pod](docs/images/offline-report.png)

The CLI uses the Kubernetes core, apps, batch, discovery, networking and storage v1 list APIs. The test suite uses synthetic HTTP responses, and a disposable Kind integration test verified the Service selector and ready-endpoint checks on Kubernetes v1.37.0. Hosted CI passed on Windows, Ubuntu and macOS, including race tests on Ubuntu and macOS. See the [verification log](docs/PROGRESS.md) for the scope of these checks.

The live command requires verified HTTPS and a kubeconfig with static credentials or anonymous access. Credential subprocesses, impersonation, redirects and configured or ambient proxies are disabled. Reports contain resource names and namespace names. See the [security model](docs/SECURITY_MODEL.md) before sharing them.

`kubectl describe pod` exposes detailed information for manual analysis. KubeRootTrace applies the same fixed rules across a namespace and reports a smaller set of evidence in a scriptable format.

See [architecture](docs/ARCHITECTURE.md), [verification and progress](docs/PROGRESS.md), the [namespace RBAC example](examples/rbac/namespace.yaml), and [troubleshooting](docs/TROUBLESHOOTING.md). Use the [contribution guide](CONTRIBUTING.md) to propose changes with synthetic tests.
