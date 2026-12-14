# Kubernetes local com kind

Este ambiente executa o bootstrap atual do worker em um cluster kind dedicado, com uma réplica e Grafana LGTM. O worker inicializa logs, métricas e traces e aguarda encerramento; ainda não consome mensagens nem extrai vídeos. O perfil local prepara diretórios temporários para vídeos e ZIPs; consulte o [guia de armazenamento local](local-storage.md). KEDA, autoscaling, RabbitMQ, serviço Spring e infraestrutura de nuvem ficam nas etapas de integração.

## Pré-requisitos

- Docker acessível, com containers Linux e Buildx/BuildKit.
- kind 0.31.0 e kubectl 1.36.1, versões usadas na validação dos manifests. O nó usa Kubernetes 1.35.0 com digest fixado, publicado para essa versão do kind. Isso não define versões de produção.
- A arquitetura da imagem deve corresponder ao daemon e ao nó: Linux/arm64 ou Linux/amd64.
- Recomenda-se reservar pelo menos 8 GiB livres no disco do host para downloads, descompactação e compilação, além de memória para o runtime. Como referência de desenvolvimento, 4 CPUs e 6 GiB para o Docker dão margem ao LGTM; ajuste conforme sua máquina. Esses valores não dimensionam processamento de vídeo.

Verifique antes de baixar imagens:

```sh
df -h .
docker info
docker buildx version
kind version
kubectl version --client
```

Use o mesmo daemon em todas as etapas: build, criação do kind e carregamento da imagem. Se o socket padrão não estiver ativo, selecione um contexto Docker válido ou defina `DOCKER_HOST` para o socket do runtime que você já utiliza. Não é necessário alterar o contexto global. Em Colima, `colima status --profile <perfil>` informa o socket.

Se um helper de credenciais estiver ausente, corrija sua instalação/configuração antes do pull. Não apague credenciais ou o arquivo Docker global. Para imagens públicas, uma configuração Docker temporária vazia é uma alternativa, desde que o plugin Buildx também esteja acessível nessa configuração. O erro `unknown command: buildx` precisa ser resolvido antes da construção.

## Criar cluster e imagem

Execute na raiz deste repositório. O kubeconfig fica em um arquivo dedicado fora do repositório; ele contém credenciais e não deve ser versionado. A variável abaixo afeta somente o terminal atual. Escolha outro caminho se esse arquivo já pertencer a um ambiente seu.

```sh
export KUBECONFIG="${TMPDIR:-/tmp}/framoryx-worker-local.kubeconfig"
export KIND_EXPERIMENTAL_PROVIDER=docker
kind create cluster --name framoryx-worker-local --config deploy/kind/cluster.yaml --kubeconfig "$KUBECONFIG" --wait 180s
kubectl --context kind-framoryx-worker-local get nodes

docker buildx build --load -t framoryx-worker-extract:kind .
kind load docker-image framoryx-worker-extract:kind --name framoryx-worker-local
```

O cluster tem um único nó control-plane e a API é publicada em `127.0.0.1`. O nome fixo evita confusão com outros ambientes. Se o cluster já existir, inspecione-o antes de reutilizar: `kind get clusters`. Para obter novamente seu kubeconfig dedicado, use `kind export kubeconfig --name framoryx-worker-local --kubeconfig "$KUBECONFIG"`.

A imagem do worker usa `imagePullPolicy: Never`: ela precisa estar carregada no kind, sem publicação em registry. `ErrImageNeverPull` indica imagem ausente, tag diferente ou arquitetura incompatível. A tag `:kind` é exclusiva deste fluxo local e não interfere na tag `:local` do Compose.

## Aplicar manifests

```sh
kubectl kustomize deploy/k8s/local
kubectl --context kind-framoryx-worker-local apply -f deploy/k8s/local/namespace.yaml
kubectl --context kind-framoryx-worker-local apply --dry-run=server -k deploy/k8s/local
kubectl --context kind-framoryx-worker-local apply -k deploy/k8s/local
kubectl --context kind-framoryx-worker-local -n framoryx-worker rollout status deployment/grafana --timeout=300s
kubectl --context kind-framoryx-worker-local -n framoryx-worker rollout status deployment/worker-extract --timeout=120s
kubectl --context kind-framoryx-worker-local -n framoryx-worker get pods,services
kubectl --context kind-framoryx-worker-local -n framoryx-worker logs deployment/worker-extract --follow
```

A criação explícita do namespace permite validar os demais objetos com dry-run no servidor antes de aplicá-los. Todos os comandos de operação fixam o contexto local.

| Recurso | Função |
|---|---|
| Namespace `framoryx-worker` | Agrupar exclusivamente os recursos deste ambiente |
| Deployment `worker-extract` | Executar uma réplica do bootstrap atual |
| Deployment `grafana` | Executar a mesma imagem LGTM fixada no Compose |
| Service `grafana` | Expor Grafana/OTLP somente dentro do cluster |

O worker não recebe Service porque não oferece porta HTTP. Não há probes artificiais: a imagem é `scratch`, sem shell, e não existe endpoint de health do consumidor. O estado `Ready` do pod indica somente que o container iniciou; não comprova consumidor conectado ou processamento disponível.

O worker roda com UID/GID 65532, filesystem de imagem somente leitura, capabilities removidas, seccomp padrão e sem token de service account. O volume temporário montado em `/tmp` é gravável e recebe `fsGroup: 65532`. O Deployment habilita `FRAMORYX_PROFILE=local` e usa `/tmp/framoryx` como raiz para fontes e ZIPs. O volume permanece em reinícios do container no mesmo pod e é descartado com a remoção ou recriação do pod. O prazo de término é de 20 segundos, compatível com os 10 segundos que o bootstrap atual reserva para finalizar a telemetria. A estratégia `Recreate` evita sobreposição durante uma atualização deste Deployment de uma réplica; ela não substitui idempotência e coordenação de tentativas.

Requests/limits são valores de desenvolvimento para o bootstrap e para o backend LGTM. Precisam de nova medição quando o processamento real for conectado; não representam limites de vídeo ou capacidade de produção.

## Acessar Grafana e OTLP

Em outro terminal, exporte o mesmo `KUBECONFIG` e execute:

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker port-forward --address 127.0.0.1 service/grafana 3000:3000
```

Abra <http://localhost:3000>. O acesso administrativo anônimo é exclusivo deste laboratório local. Não há Ingress, NodePort ou LoadBalancer. Mantenha o port-forward limitado a loopback. Se a porta estiver ocupada, use `3300:3000`.

O worker envia OTLP/HTTP para `http://grafana:4318`. Para testes de conectividade feitos no host, use outro terminal:

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker port-forward --address 127.0.0.1 service/grafana 14318:4318
```

No Grafana, consulte Prometheus para métricas e Tempo para traces. Os instrumentos usam o prefixo `framoryx.app`; a exportação está configurada para cinco segundos. O bootstrap ocioso não produz extrações nem spans fictícios. Consultas vazias não comprovam falha do backend.

Os logs JSON ficam no stdout do pod. Este ambiente não encaminha automaticamente os logs ao Loki nem configura coleta de profiles.

## Dados locais

O LGTM usa filesystem raiz somente leitura, com volumes `emptyDir` em `/data` (2 GiB) e `/tmp` (128 MiB). WAL, compactação e regras temporárias do Loki são direcionados a `/data/loki` por `LOKI_EXTRA_ARGS`; os scripts oficiais usam `/tmp` para prontidão e temporários. Os dados são descartáveis: recriar o pod, remover o namespace ou excluir o cluster perde métricas, traces, dashboards e configurações locais. Isso difere do volume persistente do Compose. Nenhum dado de vídeo ou ZIP é armazenado aqui.

## Atualizar o worker

```sh
docker buildx build --load -t framoryx-worker-extract:kind .
kind load docker-image framoryx-worker-extract:kind --name framoryx-worker-local
kubectl --context kind-framoryx-worker-local -n framoryx-worker rollout restart deployment/worker-extract
kubectl --context kind-framoryx-worker-local -n framoryx-worker rollout status deployment/worker-extract --timeout=120s
```

O restart é necessário porque recarregar uma imagem com a mesma tag não altera o template do Deployment.

## Encerrar

Interrompa os port-forwards com Ctrl+C. Para permitir o flush da telemetria antes de remover o backend:

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker scale deployment/worker-extract --replicas=0
kubectl --context kind-framoryx-worker-local -n framoryx-worker wait --for=delete pod -l app.kubernetes.io/name=framoryx-worker-extract --timeout=60s
kubectl --context kind-framoryx-worker-local delete -k deploy/k8s/local
kind delete cluster --name framoryx-worker-local --kubeconfig "$KUBECONFIG"
```

Esses comandos removem somente o namespace e o cluster dedicados. Não use limpeza global de containers, imagens, volumes ou kubeconfigs. O kubeconfig dedicado pode ser descartado depois; preserve arquivos de outros ambientes.

## Estado da validação

Em 07/12/2026, o Kustomize renderizou os manifests, o nó kind alcançou `Ready` e a versão inicial dos objetos passou por `kubectl apply --dry-run=server`. A configuração final, incluindo o filesystem somente leitura do backend, foi renderizada novamente e verificada pelo Trivy; sua validação no servidor e em execução ainda precisa ser repetida. A validação de execução dos pods não foi concluída: o disco do host esgotou durante os pulls/build e o Docker passou a reportar erros de I/O. Não foram comprovados rollout completo, ingestão OTLP, acesso Grafana ou encerramento do worker neste cluster. O cluster de teste foi removido e o Docker recuperado, preservando imagens/volume preexistentes. Libere espaço e valide esses passos antes de considerar o ambiente operacional.

Referências: [kind: criação, imagens e kubeconfig](https://kind.sigs.k8s.io/docs/user/quick-start/), [imagens oficiais do kind 0.31.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.31.0), [Kustomize no kubectl](https://kubernetes.io/docs/tasks/manage-kubernetes-objects/kustomization/) e [compatibilidade de versões do kubectl](https://kubernetes.io/releases/version-skew-policy/#kubectl).
