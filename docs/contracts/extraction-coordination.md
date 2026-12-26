# Contrato de coordenação de extrações

Estado em 21/12/2026: `0.2.0-draft`, implementado na composição local do worker e no serviço de mídia por habilitação explícita. O [OpenAPI](extraction-coordination.openapi.yaml) é a referência dos payloads, exemplos, headers e códigos de erro. O [RFC](../rfcs/0001-extraction-execution.md), a [ADR](../adrs/0001-consumo-supervisionado.md) e a [arquitetura](../arquitetura.md) explicam as responsabilidades e os fluxos.

## Autoridade e limites

O [serviço de mídia](https://github.com/Framoryx/framoryx-srv-media) é o único escritor dos metadados de negócio, reservas, desfechos e outbox no PostgreSQL. O worker recebe uma atribuição autorizada, lê o vídeo, produz/grava o ZIP e solicita o aceite técnico por HTTP. Não escreve nas tabelas de negócio e não possui banco próprio.

Não há transação distribuída entre storage, PostgreSQL e RabbitMQ. Recibo de gravação não equivale a resultado confirmado. O aceite técnico em `ExecutionCompletion.completedAt` não cria `ZipArchive`, URL, disponibilidade pública, compartilhamento ou expiração. A verificação de objetos remotos e S3 continuam pendentes; o laboratório recupera os bytes do ZIP local como prova específica.

## Transporte e operações

O provedor exige TLS mútuo, certificado de cliente validado e exatamente uma URI SAN autorizada na allowlist do executor. Essa identidade é conferida antes de divulgar estado, inclusive em respostas idempotentes. A chave de aquisição não concede autorização. O cliente Go usa CA e certificado/chave explícitos, valida hostname e não segue redirects.

Todas as rotas abaixo usam POST sob `/internal/v1/extraction-coordination`. IDs opacos vão no corpo; `lookup` permanece sem efeitos apesar do método POST. Payloads usam `application/json`, erros `application/problem+json`, e respostas são `no-store`.

| Operação | Sufixo | Resposta 200 | Efeito |
|---|---|---|---|
| Adquirir | `/acquire` | `active`, `completed` ou `failed` | Reservar ou reconhecer desfecho; recuperar reserva expirada somente quando permitido |
| Consultar | `/lookup` | `unassigned`, resumo `active`, `completed` ou `failed` | Ler estado; nunca autorizar, adquirir ou renovar |
| Renovar | `/renew` | Resumo `active` e prazo vigente | Estender somente a tentativa atual e válida |
| Concluir | `/complete` | `completed` e `completedAt` | Aceitar resultado ou reconhecer repetição idêntica |
| Informar falha | `/fail` | Falha e `recordedAt`, sem campo `kind` | Registrar falha técnica ou reconhecer repetição idêntica |

`framoryx.coordination.http.enabled` habilita as três primeiras operações; `outcomes-enabled` também é necessário para as duas últimas. A especificação declara `workerCertificate` como `mutualTLS`; ela não publica um servidor ou configura um ambiente. O contrato continua marcado como draft porque o recorte é técnico e opt-in, não porque as cinco operações estejam ausentes.

## Aquisição, lease e recuperação

`(jobId, acquisitionKey)` identifica uma aquisição lógica. Cada entrega recebe chave aleatória nova, preservada apenas nas repetições dessa aquisição em memória. Não derivar a chave de `messageId`, correlação ou requestId. O serviço cria `attemptId` e destino exclusivos; `messageId` identifica o aviso, não a autorização.

- Repetir a mesma aquisição vigente devolve a mesma identidade e o prazo atual, incluindo renovação concorrente já persistida; não renova implicitamente.
- Repetir chave expirada/substituída não cria outra tentativa: `409 attempt_obsolete`.
- Outra aquisição vigente impede concorrência autorizada: `409 attempt_unavailable`.
- `lookup` não transfere posse e não apresenta uma reserva expirada como ativa.
- Com recuperação habilitada, uma nova aquisição após expiração pode criar nova tentativa/destino sob lock do job e relógio PostgreSQL. O máximo positivo é explícito e inclui a primeira tentativa.
- Ao esgotar tentativas, o serviço persiste `attempts_exhausted`; acquire/lookup reconhecem `kind: failed`. Uma falha explicitamente reportada é terminal, sem retry geral de falhas nesta versão.

Uma transição nova exige tentativa corrente, executor autorizado e `agoraDoBanco < leaseExpiresAt`. O relógio do worker não substitui essa decisão. A supervisão renova periodicamente e cancela o processamento quando não consegue garantir a autorização, considerando margem explícita. Resposta perdida de renew não autoriza presumir extensão. Renovação não reduz prazo nem reativa tentativa encerrada, expirada ou substituída.

Lease, heartbeat AMQP e timeout de confirmação do broker são mecanismos distintos. Os parâmetros positivos e o orçamento combinado devem ser definidos para cada ambiente; números do laboratório não são limites de produto.

## Desfechos, idempotência e evidências

A conclusão compara semanticamente o resultado completo, incluindo job/vídeo/tentativa, referência, contagem, tamanho e duração. Resultado idêntico já aceito é reconhecido antes de exigir lease para nova transição, preservando `completedAt`; resultado diferente conflita. Falha idêntica preserva `recordedAt`; conteúdo diferente conflita. Na corrida entre conclusão e falha novas, só um desfecho é aceito. Tentativa obsoleta não substitui o desfecho atual.

O serviço verifica os dados e persiste o desfecho em transação antes de responder. Ele não publica disponibilidade de produto nem infere existência física do ZIP pelo metadado. O resultado exige frames e tamanho positivos; duração zero é válida. Origem e destino não podem coincidir em bucket/key, mesmo com versões diferentes. Um versionId ausente ou vazio indica versão não especificada; versão não vazia é preservada literalmente e deve respeitar a atribuição.

Uma resposta HTTP incerta não prova rollback. O handler supervisionado consulta ou repete exatamente o mesmo desfecho sem abrir vídeo, processar ou gravar de novo. Se não obtém evidência durável dentro do orçamento, mantém a entrega sem ACK e encerra a sessão após espera; o supervisor de processos deve reiniciar o worker. `attempt_obsolete` isoladamente não autoriza ACK.

O ACK normal exige conclusão/falha reconhecida no serviço. Duplicata terminal é confirmada sem reprocessamento. Mensagem inválida exige quarentena durável, mandatory e publisher confirm antes do ACK original. Upload sem confirmação pode deixar artefato órfão; após queda do processo não existe manifesto durável para reaproveitá-lo automaticamente. A recuperação pode gerar outro destino. Política de limpeza de órfãos remotos e retenção de idempotência ainda precisam ser definidas com S3.

## Correspondência com o código Go

| Contrato | Implementação | Limite |
|---|---|---|
| Atribuição e lease | `coordination.Supervisor.Reserve` → `processing.Reservation` | Preserva o prazo para supervisão; `Client.Acquire` legado adapta a porta reduzida do executor |
| Execução de bytes | `extraction.Executor` e quatro portas | Não renova lease nem decide ACK; recebe a atribuição fixada pelo handler |
| Renew/lookup/complete/fail | `processing.Coordinator`, implementado pelo Supervisor | Handler controla reconciliação; o cliente HTTP não faz retry automático |
| Resultado | `domain.ExtractionResult` | `Confirmed`/desfecho reconhecido dependem do serviço; nenhum DTO de transporte no domínio |
| Tempos de seleção | Inteiros `startNs`, `endNs`, `frameIntervalNs` → `time.Duration` | Conversão exata em int64, inclusive acima de `2^53` |
| Estado failed | `ExecutionSnapshot.Failure` e `processing.Outcome.Failure` | Acquire/lookup usam variante com kind; fail mantém representação própria |

O cliente exige URL válida, timeout e limite de resposta, proíbe credenciais/query/fragmento na URL e aceita HTTP somente em IP literal de loopback para testes. No runtime a coordenação usa HTTPS com mTLS. O cliente copia o `http.Client`, sem alterar a instância recebida. Cancelamento e prazo menor do chamador são preservados.

As respostas são verificadas por content type, tamanho, JSON único, UTF-8, campos e variantes permitidos, IDs coerentes, enums, datas e regras do domínio. Complete só reconhece o mesmo resultado enviado; fail, o mesmo conteúdo técnico. O parser Go ainda aceita chaves JSON duplicadas e associação de nomes sem diferenciar maiúsculas; isso é uma limitação conhecida, não uma regra canônica do contrato.

`errors.Is` distingue rejeição (`ErrRejected`), resultado remoto incerto (`ErrOutcomeUncertain`), indisponibilidade e obsolescência. Resposta inesperada, 5xx, timeout, rede ou 200 inválido são incertos. `detail` remoto não é copiado para o erro. O [OpenAPI](extraction-coordination.openapi.yaml) enumera os códigos e schemas aplicáveis; não tratar toda rejeição como falha terminal.

## Rastreabilidade e observabilidade

Headers W3C propagam trace/span. Correlation, journal e session vêm de origem interna confiável e são propagados nos headers canônicos, contexto, logs e atributos de spans. RequestId é novo por entrega; o serviço cria seu próprio requestId HTTP. O cliente não envia `x-request-id`; registra o identificador remoto retornado somente se for UUID v4 válido. Valores inválidos/duplicados não viram autorização ou chave de idempotência.

O executor central do cliente gera spans `coordination.<operação>` e logs `coordination.request.*`, incluindo IDs de job/tentativa quando disponíveis. Métricas `framoryx.app.coordination.requests` e `.duration` usam apenas operação e resultado. Não há IDs nas labels, payloads, credenciais, chave de aquisição ou erro remoto bruto nos logs/spans. Consulte o [esquema de logs](../logging.md).

## Evidência e pendências

Testes de cliente contra `httptest` verificam serialização, respostas e falhas, sem comprovar banco ou autorização reais. Os testes PostgreSQL/mTLS do serviço verificam transações, concorrência e identidade. Os laboratórios `make local-test` e `make kind-test` exercitam mídia, outbox, RabbitMQ, worker, bytes do ZIP e recuperação com componentes reais, incluindo limpeza. O roteiro está no [guia Kubernetes](../kubernetes-local.md).

Essa prova não cobre S3, rotação de certificados em HML, indisponibilidade regional, retomada de um processo morto durante todas as janelas possíveis ou consulta integral da jornada no APM. O desenho e os critérios de implantação estão em [arquitetura](../arquitetura.md) e [homologação](../homologacao.md). API pública, disponibilidade do ZIP e outros efeitos de negócio permanecem etapas próprias.

## Evolução

A proposta `0.1.0-draft` precedeu o serviço Spring. A revisão `0.1.1-draft` esclareceu IDs locais e transporte mTLS; a implementação inicial HTTP expunha acquire/lookup/renew. A revisão atual `0.2.0-draft` acrescenta desfechos HTTP opt-in e falha durável em acquire/lookup, com supervisão, ACK durável e recuperação limitada. O inventário antigo sem contraparte ou sem consumidor não descreve mais o estado atual.
