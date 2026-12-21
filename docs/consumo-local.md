# Consumo e coordenação no perfil local

O bootstrap pode consumir avisos reais do RabbitMQ, adquirir uma tentativa no serviço de mídia, renovar sua reserva, extrair frames, armazenar o ZIP e confirmar o desfecho no PostgreSQL. O consumidor permanece desligado por padrão e exige `FRAMORYX_PROFILE=local` nesta versão.

## Executar o laboratório integrado com limpeza automática

Requisitos: Docker ativo, Go do projeto, Java 25 com keytool, OpenSSL, Python 3 e FFmpeg/ffprobe 9.1. O script não inicia Docker nem altera os contextos globais. Os dois repositórios precisam conter a revisão compatível do contrato `0.2.0-draft`.

Com o serviço de mídia clonado, o Makefile prepara o binário, o JAR e as ferramentas antes de executar a prova:

```sh
make help
make doctor
make local-test MEDIA_DIR=/caminho/framoryx-srv-media
```

Se Java 25 não estiver no PATH, informe `JAVA_HOME=/caminho/jdk-25` ao chamar make. `MEDIA_DIR` aceita caminho relativo ou absoluto; por padrão usa o repositório irmão `../framoryx-srv-media`. `LAB_DIR` usa `/tmp/framoryx-worker-lab` para os artefatos do worker, sem escrever binários no repositório. O JAR permanece no diretório de build do serviço de mídia.

O alvo `ffmpeg` reutiliza FFmpeg/ffprobe 9.1 em `FFMPEG_PREFIX` ou compila a versão fixada pelo script existente. A primeira compilação requer compilador C, make e as ferramentas indicadas em `scripts/ci/build-ffmpeg.sh`. Para reutilizar as ferramentas já preparadas:

```sh
make local-test MEDIA_DIR=../framoryx-srv-media FFMPEG_PREFIX=/caminho/ffmpeg-9.1
```

`make local-check` executa somente a prova com os artefatos existentes. Os parâmetros `WORKER_BIN`, `MEDIA_JAR`, `FFMPEG_PREFIX` e `REPORT_DIR` permitem usar os mesmos comandos na CI. `make test` executa a suíte Go com race e FFmpeg obrigatório; `make vet` faz a análise estática e `make broker-test` valida o consumidor com um broker temporário.

Os alvos de teste encerram os recursos que criam por meio dos scripts existentes. Não há alvo para manter serviços em segundo plano, apagar volumes ou executar prune global. Binários, ferramentas compiladas, imagens e relatórios são preservados para reutilização e inspeção. O Makefile não inicia Docker/Colima; selecione seu daemon antes da execução. Para executar a jornada inteira em pods, use `make kind-test MEDIA_DIR=/caminho/framoryx-srv-media`, conforme o [guia Kubernetes](kubernetes-local.md). `make kind-extraction-test` mantém a prova de extração manual.

Os comandos diretos equivalentes continuam disponíveis:

No serviço de mídia, gere o JAR:

```sh
./gradlew --no-daemon -Pkotlin.compiler.execution.strategy=in-process bootJar
```

No worker, compile e execute o laboratório, ajustando os caminhos absolutos:

```sh
go build -o /tmp/framoryx-worker ./cmd
python3 scripts/ci/check-coordinated-flow.py \
  --media-jar /caminho/framoryx-srv-media/build/libs/framoryx-srv-media-0.0.1-SNAPSHOT.jar \
  --worker /tmp/framoryx-worker \
  --ffmpeg /caminho/ffmpeg --ffprobe /caminho/ffprobe \
  --report-dir /tmp/framoryx-coordination-report
```

O laboratório cria containers dedicados PostgreSQL e RabbitMQ, limitados a loopback, e certificados efêmeros para mTLS. Executa mídia e worker como processos locais. Insere fixtures técnicas de vídeo/job/intenção no banco e usa a outbox e o publisher reais do serviço. Essa preparação não representa API pública de upload ou solicitação.

Confere vídeo → ZIP recuperável, medidas persistidas, origem preservada, mensagem duplicada sem nova tentativa, quarentena, recuperação após expiração real e esgotamento do máximo de duas tentativas do teste. Também verifica IDs de jornada nos logs JSON. Os valores usados são do laboratório, sem dimensionar produto ou HML.

Em sucesso, erro ou interrupção tratável, encerra os próprios processos, remove os próprios containers e apaga a PKI temporária. Falha na limpeza reprova o comando. Relatórios não incluem chaves, senhas ou bancos. O script não inicia Grafana nem demonstra ingestão em um APM remoto; essa integração tem testes próprios. Para validar apenas o protocolo do consumidor, execute `bash scripts/ci/check-broker.sh`.

## Configuração do worker

As configurações abaixo são obrigatórias quando `FRAMORYX_CONSUMER_ENABLED=true`; não há defaults de orçamento. Configure as filas duráveis principal e de quarentena antes de iniciar o consumidor.

| Grupo | Variáveis |
|---|---|
| Perfil e dados locais | `FRAMORYX_PROFILE=local`, `FRAMORYX_LOCAL_STORAGE_ROOT` absoluto |
| RabbitMQ | `FRAMORYX_BROKER_URL`, `FRAMORYX_BROKER_QUEUE`, `FRAMORYX_BROKER_QUARANTINE_QUEUE`, `FRAMORYX_BROKER_CONSUMER_TAG` |
| Prazos AMQP | `FRAMORYX_BROKER_DIAL_TIMEOUT`, `FRAMORYX_BROKER_PUBLISH_TIMEOUT`, `FRAMORYX_BROKER_RETRY_DELAY`, `FRAMORYX_BROKER_ACK_TIMEOUT` |
| Coordenação | `FRAMORYX_COORDINATION_BASE_URL`, `FRAMORYX_COORDINATION_REQUEST_TIMEOUT`, `FRAMORYX_COORDINATION_MAX_RESPONSE_BYTES` |
| Identidade mTLS PEM | `FRAMORYX_COORDINATION_CA_FILE`, `FRAMORYX_COORDINATION_CERT_FILE`, `FRAMORYX_COORDINATION_KEY_FILE` |
| FFmpeg | `FRAMORYX_FFMPEG_EXECUTABLE`, `FRAMORYX_FFPROBE_EXECUTABLE`, `FRAMORYX_PROCESSING_WORKSPACE` |
| Orçamentos de processamento | `FRAMORYX_PROCESSING_MAX_INPUT_BYTES`, `FRAMORYX_PROCESSING_MAX_FRAMES`, `FRAMORYX_PROCESSING_TIMEOUT` |
| Reserva | `FRAMORYX_PROCESSING_RENEW_INTERVAL`, `FRAMORYX_PROCESSING_LEASE_MARGIN` |
| Reconciliação | `FRAMORYX_RECONCILIATION_TIMEOUT`, `FRAMORYX_RECONCILIATION_RETRY_INTERVAL` |

Durações usam a sintaxe Go, como `500ms`, `5s` ou `2m`; contagens e bytes são inteiros positivos. O orçamento combinado precisa caber no timeout de ACK. `FRAMORYX_BROKER_ACK_TIMEOUT` informa ao worker o valor configurado no broker; não modifica esse valor remotamente. Fila clássica, quorum e Amazon MQ precisam ser avaliados no ambiente correspondente antes da habilitação em HML.

O processo encerra com erro após uma entrega sem desfecho, preservando-a sem ACK e respeitando o atraso configurado. Kubernetes ou outro supervisor deve reiniciá-lo. Encerramento cancela o FFmpeg e aguarda recursos; não confirma a entrega cancelada.

## Configuração do serviço de mídia

Habilite coordenação, duração de lease e bucket de resultado explicitamente. O HTTP exige TLS do servidor, certificado de cliente obrigatório e URI SAN do executor na lista permitida. `framoryx.coordination.http.outcomes-enabled=true` habilita complete/fail. `framoryx.coordination.recovery.enabled=true` exige `framoryx.coordination.recovery.max-attempts` positivo, incluindo a primeira tentativa. A outbox também precisa ser habilitada.

Uma conclusão aceita é um desfecho técnico persistido. A recuperação local do ZIP demonstra os bytes no worker; disponibilidade pública, `ZipArchive`, API de download e validação de storage remoto são etapas posteriores. `make local-test` usa containers de dependências e processos host; `make kind-test` executa a mesma jornada técnica em pods, incluindo a outbox real, sem pressupor API pública de solicitação.
