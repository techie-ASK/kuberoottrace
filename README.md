# KubeRootTrace

Trace the cause. Restore confidence.

KubeRootTrace inspects Kubernetes status for evidence of common failures. It reports the affected resource, the observed status, possible causes, and what to investigate next.

- Pod checks cover crash loops, current or previous OOM kills, scheduling, image pulls, init exits, repeated restarts, and CPU and memory request/limit inconsistencies.
- Readiness and liveness findings use recognized Kubernetes Event summaries matched to the current Pod UID. The event records a failure at some point in its retention window.
- Workload checks cover Jobs, Deployment replica availability and rollout deadlines, StatefulSet readiness, and DaemonSet readiness. Pending Pods and incomplete Jobs may be in normal transitional states.
- Network checks cover Service selectors and ready endpoints, declared ports, EndpointSlice associations, Ingress Service dependencies, and NetworkPolicies with empty ingress or egress rule sets. Findings describe Kubernetes configuration and status. The CLI performs no application TCP or DNS reachability tests.
- Storage checks cover PVC binding and volume failure events, including NFS indicators. With cluster-wide reads enabled, the CLI also checks PV references, named StorageClasses, Node readiness and pressure, and selected Pod placement constraints.
- Correlation groups show possible contributors when related resources also have findings. They include observed relationships and evidence references. A relationship or group does not confirm causation.

## Quick start

Build from source with Go 1.27.5 or newer.

```sh
go build ./cmd/kuberoottrace
./kuberoottrace demo
./kuberoottrace demo --output json
```

On Windows, run `.\kuberoottrace.exe demo` from PowerShell. The demo uses synthetic data and needs neither kubeconfig nor an internet connection once built. See the [installation guide](docs/INSTALLATION.md) for source and candidate archives.

```text
[warning] Pod demo/demo-api container/api (pod.oom-killed)
  Evidence: lastState.terminated.reason=OOMKilled
  Probable cause (suspected): A container or node memory constraint may have triggered an out-of-memory kill.
  Next step: Compare the container's memory limit and usage with node memory pressure at the time of termination.
```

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

Snapshots store sanitized findings, relationships and check coverage. Offline analysis renders that captured evidence without querying Kubernetes. Comparison requires compatible schema versions, mode, namespace and rule sets. Compare captures from the same cluster and scope. A disappeared observation remains uncertain when its later check lacked coverage. A comparison returns exit `0` if unchanged, `1` if it shows changes, or `2` on error. Snapshot paths must name new files.

You can render the [included synthetic snapshot](examples/demo.snapshot.json) with `kuberoottrace analyze examples/demo.snapshot.json -o html`.

The CLI uses the Kubernetes core, apps, batch, discovery, networking and storage v1 list APIs. The test suite uses synthetic HTTP responses, and a disposable Kind integration test verified the Service selector and ready-endpoint checks on Kubernetes v1.37.0. Hosted CI passed on Windows, Ubuntu and macOS, including race tests on Ubuntu and macOS. See the [verification log](docs/PROGRESS.md) for the scope of these checks.

The live command requires verified HTTPS and a kubeconfig with static credentials or anonymous access. Credential subprocesses, impersonation, redirects and configured or ambient proxies are disabled. Reports contain resource names and namespace names. See the [security model](docs/SECURITY_MODEL.md) before sharing them.

`kubectl describe pod` exposes detailed information for manual analysis. KubeRootTrace applies the same fixed rules across a namespace and reports a smaller set of evidence in a scriptable format.

See [architecture](docs/ARCHITECTURE.md), [verification and progress](docs/PROGRESS.md), the [namespace RBAC example](examples/rbac/namespace.yaml), and [troubleshooting](docs/TROUBLESHOOTING.md). Use the [contribution guide](CONTRIBUTING.md) to propose changes with synthetic tests.
