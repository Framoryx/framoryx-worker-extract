#!/usr/bin/env bash
set -euo pipefail

image="${1:-framoryx-worker-extract:local}"
base="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
workspace="$(mktemp -d "${base%/}/framoryx-kind.XXXXXXXX")"
suffix="$(basename "$workspace" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9')"
cluster="framoryx-check-$suffix"
context="kind-$cluster"
kubeconfig="$workspace/kubeconfig"
report_directory="${KIND_REPORT_DIR:-${base%/}/framoryx-kind-report-$suffix}"
local_tag="framoryx-worker-extract:kind-$suffix"
owned=0
tagged=0
export KIND_EXPERIMENTAL_PROVIDER=docker

with_timeout() {
  python3 - "$@" <<'PY_KIND_TIMEOUT'
import subprocess
import sys
try:
    subprocess.run(sys.argv[2:], timeout=float(sys.argv[1]), check=True)
except (subprocess.SubprocessError, OSError) as error:
    print("Comando do laboratório falhou ou excedeu o prazo: " + str(error), file=sys.stderr)
    sys.exit(1)
PY_KIND_TIMEOUT
}

kube() {
  kubectl --kubeconfig "$kubeconfig" --context "$context" --request-timeout=30s "$@"
}

diagnostics() {
  kube -n framoryx-worker get pods,events > "$report_directory/pods-events.txt" 2>&1 || true
  kube -n framoryx-worker logs deployment/worker-extract --tail=100 > "$report_directory/worker.log" 2>&1 || true
  kube -n framoryx-worker logs deployment/grafana --tail=100 > "$report_directory/grafana.log" 2>&1 || true
}

cleanup() {
  result=$?
  trap - EXIT INT TERM
  if [[ "$owned" == 1 ]]; then
    if [[ "$result" != 0 ]]; then diagnostics; fi
    if ! with_timeout 180 kind delete cluster --name "$cluster" --kubeconfig "$kubeconfig"; then
      result=1
      printf 'Falha ao remover o cluster; removendo somente nós do laboratório.\n' >&2
    fi
    remaining="$(docker ps -a --filter "label=io.x-k8s.kind.cluster=$cluster" --format '{{.ID}}')" || result=1
    if [[ -n "${remaining:-}" ]]; then
      for node in $remaining; do
        with_timeout 60 docker rm --force --volumes "$node" || result=1
      done
    fi
    remaining="$(docker ps -a --filter "label=io.x-k8s.kind.cluster=$cluster" --format '{{.ID}}')" || result=1
    if [[ -n "${remaining:-}" ]]; then
      printf 'Ainda existem nós do laboratório após a limpeza.\n' >&2
      result=1
    fi
  fi
  if [[ "$tagged" == 1 ]]; then
    docker image rm "$local_tag" > /dev/null || result=1
  fi
  rm -rf "$workspace"
  printf 'Encerramento do laboratório Kubernetes concluído; código %s.\n' "$result"
  exit "$result"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -p "$report_directory"
for tool in docker kind kubectl python3; do command -v "$tool" > /dev/null; done
docker info > /dev/null
clusters="$(kind get clusters)"
if printf '%s\n' "$clusters" | grep -Fxq "$cluster"; then
  printf 'Nome de cluster já existente; nenhum recurso será alterado.\n' >&2
  exit 1
fi
printf '%s\n' "$cluster" > "$report_directory/cluster-name.txt"
owned=1
with_timeout 300 kind create cluster --name "$cluster" --config deploy/kind/cluster.yaml --kubeconfig "$kubeconfig" --wait 180s
docker image inspect "$image" > /dev/null
docker tag "$image" "$local_tag"
tagged=1
with_timeout 180 kind load docker-image "$local_tag" --name "$cluster"
cp -R deploy/k8s/local "$workspace/manifests"
printf '\nimages:\n  - name: framoryx-worker-extract\n    newTag: kind-%s\n' "$suffix" >> "$workspace/manifests/kustomization.yaml"
kube apply -f "$workspace/manifests/namespace.yaml"
kube apply --dry-run=server -k "$workspace/manifests"
kube apply -k "$workspace/manifests"
kube -n framoryx-worker rollout status deployment/grafana --timeout=420s --request-timeout=450s
kube -n framoryx-worker rollout status deployment/worker-extract --timeout=180s --request-timeout=210s
pod="$(kube -n framoryx-worker get pods -l app.kubernetes.io/name=framoryx-worker-extract -o 'jsonpath={.items[0].metadata.name}')"
[[ -n "$pod" ]]
kube -n framoryx-worker get pod "$pod" -o json > "$report_directory/pod.json"
python3 - "$report_directory/pod.json" <<'PY_KIND_SECURITY'
import json
import sys
with open(sys.argv[1], encoding="utf-8") as file:
    pod = json.load(file)
spec = pod["spec"]
security = spec["securityContext"]
container = next(item for item in spec["containers"] if item["name"] == "worker")
assert spec["automountServiceAccountToken"] is False
assert security["runAsNonRoot"] is True and security["runAsUser"] == security["runAsGroup"] == security["fsGroup"] == 65532
assert container["securityContext"]["readOnlyRootFilesystem"] is True
assert container["securityContext"]["allowPrivilegeEscalation"] is False
assert "ALL" in container["securityContext"]["capabilities"]["drop"]
print("Segurança do pod validada no API server.")
PY_KIND_SECURITY
KUBECONFIG="$kubeconfig" python3 scripts/ci/check-extraction.py --backend kubernetes --context "$context" --namespace framoryx-worker --pod "$pod"
printf 'Vídeo → ZIP validado em Kubernetes; encerrando o cluster dedicado.\n'
