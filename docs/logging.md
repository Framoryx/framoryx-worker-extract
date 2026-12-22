# Logs estruturados

O worker escreve um objeto JSON por linha em stdout, usando `log/slog` da biblioteca padrão e o handler de `internal/platform/logging`. O esquema é compartilhado com os serviços Spring da Framoryx para permitir consultas pelos mesmos campos.

## Campos canônicos

| Campo | Tipo | Origem |
| --- | --- | --- |
| `@timestamp` | string RFC 3339 em UTC, preservando a precisão do registro | Horário do registro (`slog.Record.Time`) |
| `level` | string em maiúsculas (`DEBUG`, `INFO`, `WARN`, `ERROR`) | Nível do registro; níveis customizados seguem `slog.Level.String()`, por exemplo `INFO+2` |
| `message` | string | Mensagem do registro |
| `service.name` | string | Configuração do logger (`framoryx-worker-extract` no executável) |
| `schema.version` | inteiro | Sempre `1` nesta versão |
| `event` | string | Atributo `event` informado pelo chamador; `application.log` quando ausente |
| `traceId`, `spanId` | string | Span ativo no `context.Context` do registro |
| `correlationId`, `journalId`, `sessionId`, `requestId` | string | Identificadores já presentes no contexto (`tracecontext`) |
| `exception.type`, `exception.message` | string | Normalização de um erro real informado em `error`, `exception` ou `err` (bridge do SDK) |

Os identificadores são omitidos quando não existem no contexto; o handler não gera valores. Correlation, journal e session são extraídos de headers internos confiáveis e emitidos quando presentes; requestId é novo por entrega. Os quatro também enriquecem os spans pelos atributos de `tracecontext`. `stack_trace` também é reservado: Go não fornece stack trace em `error`, e o handler não inventa um.

Os nomes `time`, `msg` e `service` do formato padrão do `slog` não são emitidos nem aceitos como sinônimos no nível raiz.

Campos específicos do worker são permitidos ao lado dos canônicos, preservando seus tipos JSON. Os eventos de ciclo de vida usam também `event.outcome` (`success` ou `failure`) e, nos términos de extração, `duration_ms` (inteiro em milissegundos).

Exemplo:

```json
{"@timestamp":"2026-12-05T12:00:00.123Z","level":"INFO","message":"Extração concluída","service.name":"framoryx-worker-extract","schema.version":1,"event":"extraction.succeeded","traceId":"4bf92f3577b34da6a3ce929d0e0e4736","spanId":"00f067aa0ba902b7","correlationId":"…","requestId":"…","event.outcome":"success","duration_ms":842,"frame_count":120,"archive_size_bytes":5242880}
```

## Proteção dos campos canônicos

Atributos do chamador não substituem os campos canônicos. Valem as regras:

- No nível raiz, atributos com nomes canônicos ou com os nomes legados `time`, `msg` e `service` são descartados. `event` é a exceção: uma string não branca define o evento do registro.
- `service.name`, `traceId`, `spanId`, `correlationId`, `requestId`, `journalId` e `sessionId` são descartados em qualquer profundidade, inclusive como nomes de grupo, para que consumidores não confundam valores forjados com a rastreabilidade real.
- Os demais nomes canônicos, como `message`, `level` ou `event`, continuam válidos dentro de grupos legítimos. Grupos não são achatados.
- Grupos sem nome e valores `slog.LogValuer` são resolvidos antes da verificação; seu conteúdo inline segue as regras do nível em que aparece.
- `WithGroup` com nome reservado naquele nível é ignorado, e os atributos seguintes permanecem no nível atual, sujeitos às mesmas regras.

## Opções do handler

`logging.NewJSON` aceita `*slog.HandlerOptions`:

- `Level` e `AddSource` são preservados. Com `AddSource`, o campo `source` gerado pelo `slog` fica protegido e um atributo `source` do chamador no nível raiz é descartado; sem `AddSource`, `source` é um campo comum.
- `ReplaceAttr` é aplicado somente aos atributos do chamador, com o mesmo caminho de grupos que o `slog` usaria. Ele não recebe `@timestamp`, `level`, `message`, `source` nem os campos canônicos e de contexto. Um resultado com nome reservado é descartado, e um grupo sem nome devolvido por ele passa novamente pela função e pelas regras de proteção.
- A normalização de erros ocorre depois de `ReplaceAttr` e se aplica ao valor devolvido por ela quando o nome resultante for `error` ou `exception`.
- Os atributos de `Logger.With` são processados em cada registro, portanto `ReplaceAttr` e `LogValuer` associados a eles são avaliados a cada escrita.

## Erros

`slog.Any("error", err)`, `slog.Any("exception", err)` e o helper `logging.Error(err)` geram `exception.type` (tipo Go, por exemplo `*fmt.wrapError`) e `exception.message` (`err.Error()`) no mesmo nível em que o atributo foi informado. O nível do registro não muda. `logging.Error(nil)` não gera campo.

Somente o primeiro erro de cada nível é normalizado; erros adicionais nesse nível são escritos como string sob a chave original. Chaves `error` ou `exception` com valores que não sejam `error` mantêm seu tipo.

Se a própria descrição do erro causar panic, o handler mantém o tipo e emite uma mensagem genérica, sem propagar o panic ou seu conteúdo. O handler não é um redator universal: `exception.message` reproduz o texto do erro. Cabe a quem cria o erro e a quem registra o log evitar credenciais, tokens, payloads, URLs com query string e dados pessoais nas mensagens, nos atributos e nos textos de erro.

O bootstrap também encaminha diagnósticos do OpenTelemetry pelo bridge `logr`/`slog` já presente nas dependências e instala um ErrorHandler estruturado. Isso evita que erros de exportação retornem ao logger de texto padrão do SDK. Não foi adicionado exportador OTLP de logs.

## Eventos emitidos

| Evento | Nível | Quando |
| --- | --- | --- |
| `worker.started` | `INFO` | Telemetria inicializada no bootstrap; `event.outcome=success` |
| `worker.stopping` | `INFO` | Sinal de encerramento recebido |
| `worker.stopped` | `INFO` ou `ERROR` | Encerramento da telemetria concluído (`success`) ou com erro (`failure`, com exceção normalizada) |
| `worker.failed` | `ERROR` | Falha de inicialização; o processo termina com código 1 e inclui a exceção normalizada |
| `telemetry.failed` | `ERROR` | Falha interna reportada pelo SDK, com exceção normalizada |
| `extraction.started` | `DEBUG` | `Telemetry.BeginExtraction` iniciou a observação de uma tentativa |
| `extraction.succeeded` | `INFO` | Término sem erro; inclui `duration_ms` e, quando positivos, `frame_count` e `archive_size_bytes` |
| `extraction.failed` | `ERROR` | Término com erro; inclui `duration_ms` e a exceção, sem contagens ou tamanho de arquivo |

Uma falha no encerramento da telemetria produz um único evento terminal `worker.stopped` com `failure`; o processo termina com código 1 sem repetir a exceção em outro evento.

Os eventos de extração pertencem ao observador de infraestrutura `Telemetry.BeginExtraction`. Cada tentativa registra no máximo um término, mesmo com finalizações concorrentes, e usa o contexto da tentativa, com seu span e seus identificadores. O consumidor habilitado no perfil local emite esses eventos; o bootstrap ocioso padrão não inventa extrações. Duplicatas com resultado reconhecido não contam frames produzidos novamente. `extraction.succeeded` reflete o resultado informado ao observador e não comprova entrega ou disponibilidade do arquivo para o usuário.

## Consumo

O adapter RabbitMQ registra `worker.delivery.acknowledged`, `worker.delivery.quarantined` e falhas de settlement no contexto devolvido pelo processamento; uma entrega malformada gera `worker.delivery.invalid`. O cliente HTTP centraliza os spans `coordination.<operação>` e registros `coordination.request.*` e inclui job/tentativa e IDs disponíveis sem registrar payloads, credenciais ou referências pessoais. Esses IDs entram nos logs e spans, nunca nas labels das métricas. Consulte o [fluxo coordenado](consumo-local.md).


O script `scripts/ci/check-compose.py` valida cada linha dos logs do container pelo esquema acima e confirma `worker.started` no bootstrap e `worker.stopping`/`worker.stopped` após o `SIGTERM`. Este Compose não encaminha stdout ao Loki; a coleta permanece fora do escopo desta entrega.
