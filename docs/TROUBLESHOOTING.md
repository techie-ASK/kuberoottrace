# Troubleshooting

| Symptom | What to check |
| --- | --- |
| The demo exits 1 | The built-in fixture intentionally reports findings. |
| A context or namespace is required | Supply both explicitly and check spelling. KubeRootTrace will use the requested context. |
| Access denied | Confirm the identity can list the affected API resource with the [namespace Role](../examples/rbac/namespace.yaml) and any optional Role or ClusterRole you enabled. |
| Certificate or request failure | Verify the API server address, trusted CA and local connectivity. The client requires verified HTTPS. |
| Credential plugin rejected | Use an approved kubeconfig with static bearer credentials or client certificates. |
| Some checks report incomplete | Increase the collection timeout within the supported range or use a narrower namespace. Review the per-rule note. |
| CoreDNS check is skipped or unavailable | Opt in with `--dns-namespace` and verify that the namespace contains the Deployment named `coredns`. Some distributions use other names. |
| XLSX cannot be opened after redirection | Use a shell with binary-preserving stdout redirection, such as PowerShell 7.4 or newer. |
| Snapshot cannot be created | Choose a new filename. Snapshot capture protects existing files from overwrite. |

## Disposable Kind smoke test

On a development host with Go, Docker, Kind and kubectl installed, run `bash tests/kind-smoke.sh`. The script creates a uniquely named local cluster and a temporary kubeconfig, provisions a synthetic Service, checks its findings, and removes the fixture. The ordinary Go test suite creates no cluster.
