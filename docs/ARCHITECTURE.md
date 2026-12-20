# Architecture

`cmd/kuberoottrace` handles process cancellation and delegates to the Cobra commands in `internal/cli`. `internal/config` validates flags before client creation.

`internal/kube` loads the selected kubeconfig context through client-go and issues explicit, paginated HTTPS GET requests. Narrow wire types retain only the fields needed by the rules. Collection results carry both records and per-API coverage state, including data from completed pages after a later failure. Probe events are projected to fixed categories and linked to Pod UIDs before reporting.

`internal/diagnostics` evaluates typed observations against registered rules. Findings carry deterministic resource and rule identities, evidence, a suspected cause, and a recommendation. An invalid identity reduces coverage. Sorting and exact deduplication happen before rendering.

Rules that assert a missing relationship require complete supporting collections. Service checks join Pods by selector and EndpointSlices by the Service-name label. Ingress checks compare Service references and ports in the same namespace. The CNI, live connections, and DNS lookup behavior are outside these observations.

`internal/correlation` groups findings through verified controller UIDs, Service selectors, EndpointSlice Pod references, Pod-to-node assignment, and PVC/PV links. Group evidence points back to findings. Every possible contributor is labeled as an inference and recommendations are deduplicated within each group.

`internal/report` writes terminal text, schema-versioned JSON, CSV, self-contained HTML and XLSX. Rule checks account for incomplete coverage separately from any findings. The XLSX export uses a small Office Open XML package written with the standard library, without a spreadsheet runtime dependency. The demo feeds synthetic Pods through the live command's evaluator and renderer.

`internal/snapshot` stores versioned reports and never serializes collectors or projected Kubernetes resources. Offline rendering uses the stored evidence. Comparison checks format compatibility and distinguishes observations that disappeared from those that could not be reassessed.
