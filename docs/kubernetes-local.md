# Kubernetes local com kind

Há dois laboratórios independentes: a jornada coordenada completa, com mídia, worker, PostgreSQL, RabbitMQ e Grafana LGTM, e a extração manual pelo comando `local-extract`. Ambos usam o perfil local para armazenar vídeos e ZIPs temporários no worker. Consulte também os guias de [consumo](consumo-local.md) e [armazenamento local](local-storage.md). KEDA, autoscaling e infraestrutura de nuvem continuam fora desta etapa.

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

## Validar com encerramento automático

Na raiz do repositório, com Docker acessível e Java 25:

```sh
make kind-test MEDIA_DIR=/caminho/framoryx-srv-media
```

O alvo constrói as imagens dos dois repositórios, cria um cluster `framoryx-coord-<identificador>` com kubeconfig dedicado e executa mídia, worker, PostgreSQL, RabbitMQ e Grafana. Os manifests técnicos estão em `deploy/k8s/coordinated/resources.json`; o script gera Secrets e certificados de um dia apenas em memória/disco temporário e os envia ao cluster pela entrada padrão. Nenhuma credencial está no manifesto. Todos os serviços são ClusterIP; os acessos de teste usam port-forward restrito a loopback.

O vídeo sintético é gerado com o FFmpeg da imagem e importado por um init container antes do consumo. Fixtures técnicas são inseridas no PostgreSQL; a outbox real publica o aviso, o worker usa mTLS para coordenar a execução, grava o ZIP em `/data` dentro do pod e confirma o desfecho no serviço de mídia antes do ACK. O ZIP é recuperado por `kubectl exec` e validado por conteúdo, CRC, frames, tamanho e preservação do vídeo original. Também são verificadas duplicatas, quarentena, recuperação de lease expirado, rejeição da tentativa antiga e esgotamento explícito de duas tentativas.

`IMAGE` e `MEDIA_IMAGE` definem as tags; `REPORT_DIR` define o destino dos diagnósticos. O serviço de mídia deve estar na revisão compatível do contrato `0.2.0-draft`. `MEDIA_JAR` deve apontar para um arquivo dentro de `MEDIA_DIR` para a construção da imagem. Com imagens já construídas e carregadas no daemon, use:

```sh
make kind-check IMAGE=framoryx-worker-extract:local MEDIA_IMAGE=framoryx-srv-media:local
```

Sucesso, falha e interrupção tratável encerram port-forwards, removem o cluster próprio e suas tags temporárias e apagam PKI e kubeconfig. Relatórios preservam logs com a senha redigida e o nome do cluster, sem certificados ou dados do banco. Falha no teardown reprova o comando. Docker/Colima e contextos globais não são iniciados nem alterados. As imagens de entrada e relatórios ficam disponíveis; não há laboratório permanente ao final.

Grafana recebe a configuração OTLP das aplicações; este teste verifica seu rollout. A consulta ponta a ponta dos dados no APM continua coberta pelos testes de observabilidade existentes, sem equivaler a validação de carga ou disponibilidade de download público. Valores de orçamento e retenção de arquivos efêmeros são exclusivos do laboratório.

Para testar somente a extração manual existente, sem serviço de mídia nem broker:

```sh
make kind-extraction-test
```

Os comandos diretos continuam disponíveis:

```sh
docker buildx build --load -t framoryx-worker-extract:local .
python3 scripts/ci/check-extraction.py --backend docker --image framoryx-worker-extract:local
bash scripts/ci/check-kind-extraction.sh framoryx-worker-extract:local
```

A primeira verificação cria e remove um container isolado, sem portas, com rede desabilitada, usuário 65532, raiz somente leitura e `/tmp` temporário. A segunda cria um cluster kind com nome aleatório e kubeconfig dedicado, carrega a imagem exata, valida os manifests no API server, aguarda os pods e executa importação → extração → recuperação do ZIP. As duas verificam PNG/JPEG, amostragem, todos os frames, recibos, preservação da origem, conflito e falhas sem publicação.

O validador kind remove o próprio cluster ao concluir, falhar ou receber interrupção tratável, e confere ausência dos nós. Não altera o kubeconfig global, não reutiliza clusters preexistentes e não inicia Docker/Colima. Na CI há uma segunda etapa obrigatória de limpeza. O código de saída deve ser zero para considerar a prova aprovada; falha de limpeza também reprova o teste. Esse fluxo usa vídeo sintético e não deixa um laboratório permanente para inspeção posterior.

Os builds e o smoke do container executam nativamente em amd64 e arm64 na CI; a prova Kubernetes usa um runner amd64. A mesma imagem pode ser construída para o daemon ARM64 do host, sem emulação quando o build é nativo. Imagens e relatórios de scan são ligados ao mesmo checksum de artefato.

## Operar manualmente o laboratório de extração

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

O worker não recebe Service nem probes de saúde porque ainda não oferece endpoint HTTP ou verificação de consumidor conectado. O estado `Ready` do pod indica somente que o container iniciou; não comprova consumidor conectado ou processamento disponível.

O worker roda com UID/GID 65532, filesystem de imagem somente leitura, capabilities removidas, seccomp padrão e sem token de service account. O volume temporário montado em `/tmp` é gravável e recebe `fsGroup: 65532`. O Deployment habilita `FRAMORYX_PROFILE=local` e usa `/tmp/framoryx` como raiz para fontes e ZIPs. O volume permanece em reinícios do container no mesmo pod e é descartado com a remoção ou recriação do pod. O prazo de término é de 20 segundos, compatível com os 10 segundos que o bootstrap atual reserva para finalizar a telemetria. A estratégia `Recreate` evita sobreposição durante uma atualização deste Deployment de uma réplica; ela não substitui idempotência e coordenação de tentativas.

Requests/limits são valores iniciais de desenvolvimento para o bootstrap, a extração manual e o LGTM. O worker tem scratch limitado a 1 GiB e requests/limits de ephemeral-storage de 1/2 GiB; meça memória, CPU e pico de disco com seus vídeos antes de ampliar os testes. Não representam limites do produto ou capacidade de produção.

## Extrair um vídeo próprio no pod

No laboratório manual criado acima, após o rollout, escolha um vídeo com pelo menos dois segundos de conteúdo e um destino novo para cada execução:

```sh
POD="$(kubectl --context kind-framoryx-worker-local -n framoryx-worker get pods \
  -l app.kubernetes.io/name=framoryx-worker-extract -o 'jsonpath={.items[0].metadata.name}')"

kubectl --context kind-framoryx-worker-local -n framoryx-worker exec -i "$POD" -c worker -- \
  /usr/local/bin/framoryx-worker-extract local-storage import-source \
  --bucket videos-local --key originals/video-1.mp4 < ./video-1.mp4

kubectl --context kind-framoryx-worker-local -n framoryx-worker exec "$POD" -c worker -- \
  /usr/local/bin/framoryx-worker-extract local-extract \
  --source-bucket videos-local --source-key originals/video-1.mp4 \
  --archive-bucket archives-local --archive-key manual/execution-1.zip \
  --mode sampling --frame-interval 500ms --image-format png --segment 0s:2s \
  --workspace /tmp --max-input-bytes 67108864 --max-frames 100 --timeout 30s

kubectl --context kind-framoryx-worker-local -n framoryx-worker exec "$POD" -c worker -- \
  /usr/local/bin/framoryx-worker-extract local-storage get-archive \
  --bucket archives-local --key manual/execution-1.zip > ./execution-1.zip
```

Confira o código de saída e o recibo antes de usar o ZIP. As ferramentas `/usr/bin/ffmpeg` e `/usr/bin/ffprobe` já estão na imagem e no PATH. Os valores de bytes, frames, prazo e volume são configurações operacionais iniciais, não limites do produto. O [guia do perfil local](local-storage.md) explica versões, conflitos e falhas após o armazenamento.

Essa é uma execução manual completa de vídeo → ZIP. Não cria job/attempt nem atualiza status no serviço Spring. O bootstrap do Deployment permanece aguardando trabalho; executar o comando não liga um consumidor RabbitMQ. Guarde o ZIP no host e encerre o laboratório ao terminar.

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

O LGTM usa filesystem raiz somente leitura, com volumes `emptyDir` em `/data` (2 GiB) e `/tmp` (128 MiB). O diretório padrão `/var/tempo` também recebe um subdiretório do volume de dados para WAL e arquivos internos do Tempo 3, compartilhando o limite de 2 GiB. WAL, compactação e regras temporárias do Loki são direcionados a `/data/loki` por `LOKI_EXTRA_ARGS`; os scripts oficiais usam `/tmp` para prontidão e temporários. O log do Tempo está habilitado para diagnosticar falhas de inicialização. Os dados são descartáveis: recriar o pod, remover o namespace ou excluir o cluster perde métricas, traces, dashboards e configurações locais. Isso difere do volume persistente do Compose. Nenhum dado de vídeo ou ZIP é armazenado aqui.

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

## Evidências e limites

A CI separa os builds e scans das imagens amd64/arm64, o smoke de extração no container de cada arquitetura e o laboratório kind com validação no API server e teardown. Consulte o resultado da revisão exata no GitHub; um manifest renderizado sozinho não comprova execução do fluxo.

A prova coordenada cobre a jornada técnica Spring/RabbitMQ, segurança dos pods e ZIP por `kubectl exec`, seguida da remoção do cluster. O laboratório manual descrito nas seções anteriores cobre somente extração. Nenhum deles configura coleta automática de logs no Loki ou substitui validação de carga. O job Compose existente cobre ingestão OTLP/Grafana separadamente. O teste em CI não significa que o daemon Docker esteja disponível no host do desenvolvedor.

Para testes automatizados, prefira o validador com encerramento automático. No laboratório manual, interrompa todos os port-forwards com Ctrl+C e execute a seção de encerramento antes de terminar. Não use limpeza global ou pare recursos de outros ambientes.
