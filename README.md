# Framoryx Worker Extract

Worker Go para a extração de frames e geração de arquivos ZIP. O repositório contém o domínio, a orquestração por portas, consumo supervisionado e adapters reais no perfil local, logs JSON e exportadores de métricas e traces por OTLP/HTTP. O adapter FFmpeg/ffprobe processa vídeos reais pela porta de processamento; o comando `local-extract` o utiliza no perfil local. A imagem inclui FFmpeg e ffprobe para execução manual no container e no Kubernetes local.

O executável inicializa a observabilidade e mantém o consumidor desligado por padrão. No perfil local, `FRAMORYX_CONSUMER_ENABLED=true` habilita RabbitMQ, coordenação mTLS, renovação de lease e extração real, com ACK somente após desfecho durável. O [guia de consumo integrado](docs/consumo-local.md) apresenta configurações explícitas e um laboratório com limpeza automática. O comando `local-extract` continua disponível para extração manual.

O [contrato de coordenação HTTP/OpenAPI](docs/contracts/extraction-coordination.md) cobre aquisição, consulta, renovação, conclusão e falha com o serviço de mídia. A [ADR de consumo](docs/adrs/0001-consumo-supervisionado.md) registra ACK, recuperação após lease expirado e máximo explícito de tentativas. O transporte mTLS usa CA e certificado/chave do ambiente. Complete/fail e recuperação no serviço exigem habilitações próprias; o aceite técnico não publica uma URL de download.

O [índice da documentação](docs/README.md) reúne guias, contratos e decisões. A [arquitetura](docs/arquitetura.md) apresenta os desenhos de containers, componentes e sequência da jornada técnica, com os limites de HML e produto explícitos.

O [guia de processamento real](docs/processamento-local.md) descreve seleção temporal, formatos, limites operacionais e os critérios de validação em container e Kubernetes.

Use `make help` para os comandos de desenvolvimento. `make local-test MEDIA_DIR=/caminho/framoryx-srv-media` prepara e valida a jornada coordenada com encerramento automático; `make kind-test MEDIA_DIR=/caminho/framoryx-srv-media` constrói as duas imagens e valida a jornada coordenada completa no kind. `make kind-extraction-test` mantém a prova de extração manual. `make test` e `make vet` executam as verificações Go. O Docker deve estar ativo; os alvos não iniciam Colima nem mantêm um laboratório permanente.

## Armazenamento local de vídeos e ZIPs

O [guia do perfil local](docs/local-storage.md) descreve as variáveis do perfil, a carga de vídeos e a recuperação de ZIPs pelo executável dentro do container. O Deployment local habilita esse perfil; no Compose, use o overlay `compose.local-storage.yaml`.

## Executar localmente com Kubernetes

O [guia de kind e kubectl](docs/kubernetes-local.md) contém o cluster local, os manifests Kustomize, a construção/carregamento da imagem e os comandos de operação. O laboratório coordenado reúne mídia, worker, PostgreSQL, RabbitMQ e Grafana LGTM, com serviços ClusterIP e acesso temporário em loopback. Há também um laboratório separado de extração manual. Não inclui autoscaling/KEDA. O fluxo Docker Compose abaixo continua disponível.

## Executar localmente com Grafana

Pré-requisitos: Docker com daemon ativo, BuildKit habilitado e Docker Compose v2.20 ou superior. Em macOS, o runtime precisa oferecer containers Linux. Reserve memória para o worker e para o backend de observabilidade; o LGTM reúne vários processos no mesmo container.

Na raiz deste repositório:

```sh
docker compose config --quiet
docker compose up --build --detach --wait --wait-timeout 240
docker compose ps
```

Abra o Grafana em <http://localhost:3000>. O acesso administrativo anônimo é habilitado exclusivamente para este ambiente local; as portas são publicadas em `127.0.0.1`.

O Compose contém dois serviços:

| Serviço | Responsabilidade |
| --- | --- |
| `worker` | Compilar e executar o worker, enviando métricas e traces para `http://grafana:4318` |
| `grafana` | Executar o Grafana LGTM com Collector OTLP, Prometheus, Tempo, Loki e Pyroscope |

O worker aguarda a prontidão do LGTM antes de iniciar. O healthcheck é o fornecido pela imagem LGTM; o worker ainda não oferece uma verificação de prontidão do consumidor. Durante a parada pelo Compose, o worker recebe `SIGTERM` antes do backend e dispõe de 20 segundos para concluir seu encerramento, que atualmente reserva até 10 segundos à telemetria.

Para alterar as portas no host:

```sh
GRAFANA_PORT=3300 OTLP_HTTP_PORT=14318 docker compose up --build --detach --wait --wait-timeout 240
```

Essas variáveis alteram somente as portas publicadas. A comunicação interna continua em `http://grafana:4318`. O receptor OTLP/HTTP também fica acessível no host pela porta `4318`, ou pelo valor de `OTLP_HTTP_PORT`.

## Consultar telemetria e logs

No Grafana, abra **Explore** e escolha:

- **Prometheus** para métricas. O prefixo original é `framoryx.app`; a tradução para Prometheus pode substituir pontos por sublinhados e acrescentar sufixos de tipo/unidade. A consulta `{__name__=~"framoryx[._]app[._].*"}` encontra os dois formatos.
- **Tempo** para traces, filtrando pelo atributo `service.name=framoryx-worker-extract`.

O intervalo de exportação de métricas no Compose é de cinco segundos. O bootstrap ocioso não registra extrações ou spans de processamento, portanto consultas vazias são esperadas até que a instrumentação seja utilizada por uma execução real. Registrar os instrumentos não equivale a produzir pontos de métricas. O ambiente não gera dados fictícios.

Os logs JSON do worker são escritos em stdout, um objeto por linha, e podem ser acompanhados com:

```sh
docker compose logs --follow worker
```

Cada linha segue o esquema compartilhado com os serviços Spring: `@timestamp` em UTC, `level`, `message`, `service.name`, `schema.version`, `event` e, quando presentes no contexto, `traceId`, `spanId`, `correlationId`, `journalId`, `sessionId` e `requestId`. Erros aparecem como `exception.type` e `exception.message`. O bootstrap registra `worker.started`, `worker.stopping` e `worker.stopped`; uma falha fatal registra `worker.failed`. Campos, proteção contra valores forjados, opções do handler e responsabilidades do chamador estão em [logs estruturados](docs/logging.md).

Este Compose não encaminha automaticamente stdout ao Loki. A presença da fonte Loki no Grafana não significa que os logs do worker já foram ingeridos. Também não há coleta automática de profiles; a auto-instrumentação eBPF está desabilitada.

## Validar o ambiente

Com Docker, Compose e Python 3 disponíveis:

```sh
python3 scripts/ci/check-compose.py
```

O script usa um projeto Compose com nome exclusivo e volume descartável. Ele verifica o bootstrap, o esquema dos logs e as permissões do worker, envia uma métrica e um trace de conectividade por OTLP, consulta ambos pelo Grafana, encerra o worker por `SIGTERM`, confirma os eventos de encerramento e verifica que uma pasta do Grafana persiste após recriar o container. Ao terminar, tenta preservar diagnósticos e remover exclusivamente os containers e volumes desse projeto de validação, inclusive em falhas. As portas alternativas `GRAFANA_PORT` e `OTLP_HTTP_PORT` também são respeitadas.

Os sinais de teste usam o serviço `framoryx-compose-validation` e a métrica `framoryx.app.validation.connectivity`; não representam extrações de vídeo. A validação de ingestão exercita o receptor e as fontes de dados do backend. Ela não comprova que um consumidor ou um adapter de extração já esteja implementado no worker.

Na CI, o script usa `--no-build` para executar a imagem construída e compartilhada como artefato entre os jobs, com checksum conferido. Os [jobs e gates da CI](docs/ci.md) verificam também as imagens Linux/amd64 e Linux/arm64, sem publicar em um registro.

## Encerrar e preservar os dados

```sh
docker compose down
```

O volume `grafana-data` preserva dados e configurações do LGTM entre recriações. Para descartar exclusivamente os volumes deste projeto junto com seus containers:

```sh
docker compose down --volumes
```

## Imagem do worker

```sh
docker build --tag framoryx-worker-extract:local .
```

O Dockerfile compila com Go `1.26.12`, em estágio separado, e produz um binário Linux sem CGO. A imagem final usa Alpine `3.25.1` por digest e o pacote `ffmpeg=9.1-r0`, incluindo ffprobe, bibliotecas e certificados da base. Executa como `65532:65532`, recebe sinais diretamente pelo entrypoint e suporta Linux amd64/arm64 com builds nativos. O runtime agora possui shell BusyBox; o perfil local executa `local-extract` com as ferramentas no PATH. As [referências de componentes de terceiros](THIRD_PARTY_NOTICES.md) acompanham a imagem. Os três pacotes BusyBox são recompilados da receita oficial corrigida e fixada do Alpine, com verificação dos fontes e assinatura de build; somente a chave pública é incluída no runtime.

O contexto de build é uma lista permitida de `go.mod`, `go.sum`, `cmd/` e `internal/`, além dos próprios arquivos de build. O Compose executa o worker com filesystem somente leitura, sem capabilities e sem permissão para elevar privilégios. As imagens de build e observabilidade têm versões e digests fixados; atualizar a versão exige atualizar também o digest. O LGTM mantém o usuário padrão do fornecedor para inicializar o volume `/data`.

O LGTM foi escolhido como ferramenta local de desenvolvimento. Este Compose não define implantação, autenticação, retenção ou topologia de produção. Referências: [Grafana LGTM](https://github.com/grafana/docker-otel-lgtm/tree/v0.41.1), [build em múltiplos estágios](https://docs.docker.com/build/building/multi-stage/) e [ordem de inicialização e encerramento do Compose](https://docs.docker.com/compose/how-tos/startup-order/).

Se aparecer `Cannot connect to the Docker daemon`, inicie o runtime Docker e selecione seu contexto antes de subir o ambiente. Se `docker compose` não for reconhecido, instale o plugin Compose pelo procedimento do seu runtime. Somente o cliente `docker` não é suficiente para construir ou executar os containers.

## Preparação de homologação

A CI valida PRs e pushes para `develop` e `main`. A prontidão do serviço e as definições de infraestrutura pendentes estão em [homologação](docs/homologacao.md).


Para validar a imagem sem manter containers ou pods ativos, execute o [smoke com encerramento automático](docs/kubernetes-local.md#validar-com-encerramento-automático). O mesmo guia separa a prova manual da jornada coordenada real mídia–RabbitMQ–worker. Ambas são técnicas e não oferecem API pública de solicitação/download.
