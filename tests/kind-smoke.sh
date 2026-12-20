#!/usr/bin/env bash
set -euo pipefail

for tool in kind kubectl docker go; do
  command -v "$tool" >/dev/null || { printf '%s required\n' "$tool" >&2; exit 2; }
done
docker info >/dev/null
export KIND_EXPERIMENTAL_PROVIDER=docker
temp_root=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
work=$(mktemp -d "$temp_root/krt-kind.XXXXXXXX")
kubeconfig="$work/kubeconfig"
cluster="kuberoottrace-smoke-$$-$RANDOM"
created=0
cleanup() {
  local status=$?
  local resolved
  if (( created )); then
    KUBECONFIG="$kubeconfig" kind delete cluster --name "$cluster" || status=1
  fi
  if resolved=$(cd -- "$work" && pwd -P) &&
    [[ "$(dirname -- "$resolved")" == "$temp_root" && "$(basename -- "$resolved")" == krt-kind.* ]]; then
    rm -rf -- "$resolved"
  fi
  exit "$status"
}
trap cleanup EXIT
if kind get clusters | grep -Fxq "$cluster"; then
  printf '%s\n' 'Generated Kind cluster name already exists' >&2
  exit 2
fi

kind create cluster --name "$cluster" --kubeconfig "$kubeconfig" --wait 2m
created=1
context="kind-$cluster"
namespace=kuberoottrace-smoke
kubectl --kubeconfig "$kubeconfig" --context "$context" version
kubectl --kubeconfig "$kubeconfig" --context "$context" create namespace "$namespace"
kubectl --kubeconfig "$kubeconfig" --context "$context" --namespace "$namespace" create -f - <<'YAML'
apiVersion: v1
kind: Service
metadata:
  name: synthetic
spec:
  selector:
    app: nonexistent
  ports:
    - port: 80
      targetPort: 8080
YAML

binary="$work/kuberoottrace$(go env GOEXE)"
go build -o "$binary" ./cmd/kuberoottrace
code=0
"$binary" check --kubeconfig "$kubeconfig" --context "$context" --namespace "$namespace" > "$work/report.txt" || code=$?
[[ "$code" == 1 ]]
grep -F 'zero Pod label sets match the Service selector' "$work/report.txt"
grep -F 'zero nonterminating endpoints' "$work/report.txt"
