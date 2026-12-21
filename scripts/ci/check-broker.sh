#!/usr/bin/env bash
set -euo pipefail

run_id="${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}-$(python3 -c 'import uuid; print(uuid.uuid4().hex[:12])')"
name="framoryx-broker-$run_id"
password="$(python3 -c 'import uuid; print(uuid.uuid4().hex)')"
owned=0

cleanup() {
  result=$?
  trap - EXIT INT TERM
  if [[ "$owned" == 1 ]]; then
    if [[ "$result" != 0 ]]; then docker logs --tail 40 "$name" >&2 || true; fi
    docker rm --force --volumes "$name" > /dev/null || result=1
    remaining="$(docker ps -aq --filter "name=^/$name$" --filter "label=framoryx.run=$run_id")" || result=1
    if [[ -n "${remaining:-}" ]]; then result=1; fi
  fi
  printf 'Encerramento do broker de teste concluído; código %s.\n' "$result"
  exit "$result"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
docker info > /dev/null
if docker container inspect "$name" > /dev/null 2>&1; then
  printf 'Nome de container já existe; teste cancelado.\n' >&2
  exit 1
fi
docker pull rabbitmq:4.4.1-management-alpine
docker create --name "$name" --label "framoryx.run=$run_id" --label framoryx.validation=broker \
  --label "framoryx.ci-run=${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}" \
  -e RABBITMQ_DEFAULT_USER=validation -e "RABBITMQ_DEFAULT_PASS=$password" \
  --publish 127.0.0.1::5672 --memory 768m --cpus 2 \
  rabbitmq:4.4.1-management-alpine > /dev/null
owned=1
docker start "$name" > /dev/null
ready=0
for ((attempt=0; attempt<60; attempt++)); do
  if docker exec --user rabbitmq "$name" rabbitmq-diagnostics -q check_running > /dev/null 2>&1; then
    ready=1
    break
  fi
  if [[ "$(docker inspect --format '{{.State.Running}}' "$name")" != true ]]; then break; fi
  sleep 1
done
if [[ "$ready" != 1 ]]; then
  printf 'Broker de teste não iniciou no prazo.\n' >&2
  exit 1
fi
port="$(docker inspect --format '{{(index (index .NetworkSettings.Ports "5672/tcp") 0).HostPort}}' "$name")"
FRAMORYX_RABBITMQ_TEST_URL="amqp://validation:$password@127.0.0.1:$port/" \
FRAMORYX_RABBITMQ_REQUIRED=1 go test -race -count=1 ./tests/adapters/rabbitmq
