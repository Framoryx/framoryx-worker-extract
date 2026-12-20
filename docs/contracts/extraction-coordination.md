# Contrato de coordenação de extrações

Estado em 20/12/2026: revisão `0.2.0-draft`, com `failed` em acquire/lookup, renovação supervisionada e desfechos HTTP opt-in no serviço de mídia. O [guia integrado](../consumo-local.md) descreve a composição local; as seções datadas preservam a evolução do contrato. A autoridade dos metadados e do relógio permanece no serviço de mídia.

O [RFC 0001](../rfcs/0001-extraction-execution.md) continua sendo a referência das responsabilidades. O serviço de negócio é a autoridade dos metadados, das tentativas e do relógio. O worker lê o vídeo, produz e envia o ZIP por suas portas; ele solicita ao serviço o aceite do resultado e não escreve diretamente nas tabelas de negócio. Não há transação distribuída entre banco, armazenamento e broker.

## Repositórios e serviço Spring

O inventário de 28/11/2026 encontrou somente `framoryx-worker-extract`. Desde então, o serviço de negócio passou a existir em `Framoryx/framoryx-srv-media`, conforme a [seção Contraparte Spring do RFC 0001](../rfcs/0001-extraction-execution.md#contraparte-spring); ele publica uma revisão `0.1.1-draft` deste contrato e ainda não expõe os endpoints de coordenação. A tabela abaixo preserva o registro original.

| Informação | Worker Go | Contraparte Spring |
| --- | --- | --- |
| Repositório | [Framoryx/framoryx-worker-extract](https://github.com/Framoryx/framoryx-worker-extract) | Não encontrado; `framoryx-srv-media` é somente um nome sugerido |
| Papel | Orquestrar processamento e manipular os bytes por portas | Autoridade proposta dos metadados de vídeos/ZIPs, jobs e tentativas |
| Stack | Go, domínio e aplicação independentes de SDKs externos | Spring Framework é escolha do projeto; Java ou Kotlin e respectivas versões ainda precisam ser definidos |
| Persistência de negócio | Não possui escrita direta nas tabelas da contraparte | Persiste atribuição, estado, resultado e intenção de efeitos duráveis; banco e ferramenta de migração pendentes |
| HTTP interno | Cliente isolado em `internal/adapters/coordination`, não conectado ao runtime | Futuro provedor das cinco operações desta proposta |
| Situação | Domínio, orquestração com dependências simuladas, observabilidade, Docker e CI existentes | Contrato proposto; sem aplicação, servidor ou endpoint publicado |
| Infraestrutura | Ambiente local com Grafana LGTM e imagens Linux | Porta, domínio, hospedagem, banco, broker e autenticação ainda não definidos |

O nome sugerido identifica a autoridade dos recursos de mídia; não aprova um novo microsserviço, separação entre vários serviços ou adoção de Spring Boot. Autenticação, compartilhamento, expiração, API pública e regras de retenção não são implementados neste contrato de execução.

## Operações propostas

Todos os payloads usam `application/json`; erros usam `application/problem+json`. Os IDs ficam no body, sem assumir formato apropriado para um segmento de URL. A consulta usa POST para transportar essa identidade opaca e continua sendo uma operação sem efeitos. As respostas usam `Cache-Control: no-store`.

Toda chamada deve ter identidade e autorização verificadas antes de consultar ou divulgar estado, inclusive em respostas idempotentes. Reconhecer um aceite antes de checar o lease não dispensa essa proteção; o mecanismo de autenticação permanece pendente.

| Operação | Rota POST | Resposta 200 | Efeito permitido |
| --- | --- | --- | --- |
| Adquirir | `/internal/v1/extraction-coordination/acquire` | `active` com job/destino/lease ou `completed` com resultado aceito | Criar atomicamente uma tentativa somente se elegível; reconhecer aquisição ou conclusão anterior |
| Consultar | `/internal/v1/extraction-coordination/lookup` | `unassigned`, resumo `active` ou `completed` | Ler estado; não adquirir, renovar, recuperar ou autorizar execução |
| Renovar | `/internal/v1/extraction-coordination/renew` | Resumo `active` com prazo vigente | Estender somente a autorização atual e ainda válida |
| Concluir | `/internal/v1/extraction-coordination/complete` | `completed` com resultado e instante duráveis | Aceitar um resultado ou reconhecer uma repetição idêntica |
| Informar falha | `/internal/v1/extraction-coordination/fail` | Falha e `recordedAt` duráveis | Encerrar a tentativa válida ou reconhecer uma repetição idêntica |

`unassigned` significa ausência de tentativa ativa e de resultado aceito; não promete elegibilidade, retry ou estado final do produto. O serviço continua decidindo se uma nova aquisição é admissível. O resumo `active` de consulta não contém origem/destino e não transfere a autorização a outro executor. Uma reserva expirada não pode ser apresentada como ativa, mesmo antes de o serviço criar uma substituta.

## Aquisição e posse

`(jobId, acquisitionKey)` identifica uma chamada lógica de aquisição. O worker mantém a mesma chave somente nas repetições dessa chamada, inclusive depois de perder uma resposta HTTP. Execuções independentes, inclusive entregas duplicadas do broker em outro executor, usam chaves próprias; a chave não deve ser derivada somente do job, da mensagem ou do `requestId`.

O serviço vincula a aquisição ao chamador autorizado. Uma chave identifica repetição e não funciona como credencial, token de lease ou permissão para assumir outra execução. O mecanismo de identidade do chamador permanece pendente de definição antes da integração real.

O serviço deve verificar atomicamente:

1. Se há um resultado aceito para o job, devolver `completed`, sem criar tentativa.
2. Se a mesma aquisição já foi aceita e a tentativa continua vigente e válida, devolver a mesma tentativa, origem, opções e destino, com o `leaseExpiresAt` vigente lido do serviço, sem renová-lo. O prazo será igual ao anterior somente se nenhuma renovação ocorreu; não devolver um snapshot antigo de lease após uma renovação concorrente.
3. Se a aquisição anterior dessa chave expirou, foi encerrada ou substituída sem conclusão aceita, devolver `409 attempt_obsolete`; não reciclar a chave para outra tentativa.
4. Se outra aquisição detém uma tentativa ativa, devolver `409 attempt_unavailable`.
5. Se o job não é elegível, devolver `409 job_not_eligible`. Se elegível, atribuir a nova tentativa e seu destino em uma única transação antes de responder.

Consultas e reenvios não criam novas tentativas implicitamente. Após reinício, um executor sem a chave antiga consulta o estado, aguarda ou solicita a recuperação autorizada pelo serviço; não reconstrói a aquisição antiga a partir da correlação dos logs. O horizonte de retenção dos registros de idempotência precisa ser compatível com a recuperação do job; não há TTL numérico definido aqui.

## Reserva e renovação

`leaseExpiresAt` é atribuído pelo serviço. Uma transição nova exige tentativa vigente e `agoraDoServiço < leaseExpiresAt`. O relógio local do worker não autoriza operações nem substitui a verificação transacional no serviço. A duração, frequência de renovação, margem de segurança e timeouts de rede continuam pendentes; nenhum timestamp de exemplo define um default.

Renovar não reduz o prazo, não cria outra tentativa e não reativa reserva expirada, encerrada ou substituída. O pedido não deixa o worker escolher a duração. Uma repetição de renovação pode devolver outro prazo conforme a política do serviço; não se promete idempotência temporal dessa operação. Se a resposta se perder, o worker não presume que recebeu uma extensão: consulta e reconcilia sua tentativa conhecida antes de continuar conforme o protocolo de ciclo de vida que ainda será implementado.

Perder a autorização exige interromper novas operações. Como o processo antigo pode demorar a parar, a confirmação no serviço também precisa impedir a publicação de uma tentativa obsoleta. Lease não é ACK, heartbeat ou renovação do timeout de entrega do broker.

## Conclusão, duplicatas e concorrência

A confirmação recebe o `ExtractionResult` completo. O serviço compara valores semânticos dos campos, incluindo identidades, referência/versionamento, contagem, tamanho e duração; ordem dos campos JSON, espaços de serialização e cabeçalhos de tracing não mudam a comparação. `versionId` ausente e vazio representam a mesma versão não especificada; uma string de versão não vazia é preservada literalmente. Não aparar ou normalizar strings dos campos de negócio.

A transação de conclusão deve:

1. Reconhecer primeiro o resultado idêntico já aceito para aquela tentativa e devolver o mesmo `completedAt`, inclusive depois da expiração do lease. Não repetir disponibilidade, notificações ou intenção de publicação.
2. Rejeitar um resultado diferente para a mesma tentativa já aceita com `409 result_conflict`.
3. Para um novo aceite, exigir tentativa vigente, autorização e lease válido; uma tentativa antiga recebe `409 attempt_obsolete`.
4. Validar vídeo/job/tentativa, medidas e destino autorizado. A identidade do resultado precisa corresponder à atribuição persistida, sem confiar apenas nos campos recebidos.
5. Persistir resultado, transições, instante de disponibilidade e intenções duráveis de efeitos na mesma transação; responder 200 somente depois do commit.

O serviço deve garantir um resultado oficial por job e coordenar atomicamente aquisição, renovação, conclusão e falha concorrentes com garantias do banco escolhido. Dois resultados iguais concorrentes convergem ao mesmo aceite; dois conteúdos diferentes não podem ser ambos aceitos. O documento não escolhe locking, isolamento, tabelas ou implementação de outbox.

O ZIP precisa ter frames e tamanho positivos. `processingDurationNs=0` é válido. Origem e destino não podem coincidir em bucket e chave, mesmo com versões diferentes. O arquivo confirmado precisa usar bucket/chave do destino autorizado; quando a versão do destino foi fixada e não é vazia, a versão também deve coincidir. Referências sem versão exigem outra garantia de imutabilidade da origem pelo serviço. Referência e metadados recebidos não provam integridade física ou existência de todos os frames: a validação das evidências do armazenamento precisa ser definida antes do aceite real.

Upload concluído, presença do objeto e recibo validado não equivalem ao aceite do serviço. Se a resposta de conclusão se perder, consultar ou repetir o mesmo resultado pode resolver a ambiguidade; não iniciar outra extração automaticamente. Se o worker cair antes de reportar, o contrato não promete reconstruir `ExtractionResult` somente pelo tamanho/chave do ZIP: recuperação e eventual manifesto durável continuam pendentes.

## Registro de falha

O worker informa `jobId`, `attemptId` e um código/mensagem técnica. O serviço determina classificação, elegibilidade futura e estado oficial do job; receber uma falha não inicia retry, não publica nova mensagem e não torna a falha definitiva automaticamente.

Uma falha idêntica previamente aceita é reconhecida antes de exigir lease válido, preservando `recordedAt` e efeitos. Conteúdo diferente recebe `409 failure_conflict`. Uma nova falha exige a tentativa vigente e válida; não pode substituir uma conclusão aceita. Falha de limpeza após `Confirmed=true` deve ser informada como diagnóstico, preservando o resultado oficial, sem transformar o sucesso em falha da tentativa.

Verificar vigência/lease, registrar a falha, encerrar a autorização e registrar intenções duráveis de efeitos fazem parte da mesma transação. Na corrida entre uma nova conclusão e uma nova falha, apenas um desfecho é aceito; o outro recebe `attempt_obsolete`. Renovação concorrente não pode reativar uma tentativa encerrada. Repetições de um desfecho já aceito seguem suas regras de idempotência.

## Erros e resultado incerto

| HTTP | Código | Tratamento do contrato |
| --- | --- | --- |
| 400 | `invalid_request` | JSON, representação ou regra de domínio inválida; sem aceitação parcial |
| 401/403 | `unauthenticated` / `forbidden` | Códigos reservados à integração protegida; mecanismo de identidade ainda não definido |
| 404 | `job_not_found` | Estado não disponível; não prova ausência de efeitos anteriores |
| 409 | `job_not_eligible` / `attempt_unavailable` | Aquisição recusada; não executar nem criar tentativa local |
| 409 | `attempt_obsolete` | Aquisição/tentativa expirada, encerrada ou substituída; não autoriza novas operações |
| 409 | `result_conflict` / `failure_conflict` | Reenvio com conteúdo diferente do já aceito; não sobrescrever |
| 500/503 | `internal_error` / `coordination_unavailable` | Estado potencialmente incerto; consultar/reconciliar, sem assumir rollback ou retry ilimitado |

Os detalhes seguem [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html), com `code` como extensão estável e explicações em português. `type=about:blank` descreve o status HTTP; a aplicação decide pelo status/código, sem interpretar `detail` como controle. Não devolver credenciais, tokens ou stack traces. Conexão interrompida/timeout não fornece resposta HTTP e tampouco prova que o commit não ocorreu. Não há classificação ou limite de retries implementados nesta proposta.

## Representação e limites do schema

Todos os IDs de negócio, buckets e chaves são strings opacas não vazias/não brancas; espaços válidos são preservados. Versão ausente ou vazia mantém a semântica atual de versão não especificada. A validação de strings deve permanecer compatível com `strings.TrimSpace` do domínio, incluindo seus caracteres Unicode; o pattern do schema é uma verificação inicial e não substitui essa regra.

Inteiros usam `integer`/`int64`, de zero ou um até `9223372036854775807`, conforme o campo. Essa faixa é uma restrição técnica do modelo existente, não um novo limite de produto. Durações e offsets têm sufixo `Ns` e usam nanossegundos inteiros. Go deve decodificar diretamente em DTOs `int64`; JVM deve preservar `Long` e converter com precisão para duração. Não passar por `float64`, milissegundos ou `JavaScript Number`; um consumidor JavaScript precisará de parsing apropriado de inteiros grandes. Exemplos de limites incluem `9007199254740993`, acima da precisão inteira exata de um Number IEEE 754.

O schema valida campos, tipos, enums, faixa técnica, trecho não vazio na coleção e intervalo positivo em `sampling`/zero em `all_frames`. O serviço ainda deve verificar `endNs > startNs`, ordem cronológica, ausência de sobreposições, identidades relacionadas, destino e precedência das regras transacionais. Trechos adjacentes são válidos. Formato explícito `png` ou `jpeg`; não há default, ordenação automática, limite máximo de trechos, qualidade de imagem ou regra de contagem de frames definidos aqui. Campos desconhecidos devem ser rejeitados nesta primeira versão para evitar aceitação silenciosa de parâmetros.

Cabeçalhos W3C `traceparent`/`tracestate` propagam tracing. `x-correlation-id` preserva o UUID v4 válido de um fluxo interno confiável; `x-request-id` é novo a cada chamada HTTP e retentativa. Valores inválidos são descartados/substituídos, sem transformar cabeçalho inválido em chave de idempotência ou autorização. O contexto recebido só é confiável depois de verificar a origem pelo mecanismo ainda pendente.

Não há `securitySchemes` escolhido no rascunho: isso não aprova acesso anônimo. O OpenAPI não publica um servidor e não é uma configuração de deploy. Antes de implementar/expor as rotas, precisam ser definidos identidade, autorização por operação, transporte e proteção das referências; este incremento não implementa essas regras.

## Correspondência com o código atual

| Contrato | Modelo/porta existentes | Limite atual |
| --- | --- | --- |
| `AcquisitionRequest` | `ExecutionRequest{JobID, AcquisitionKey}` / `Coordinator.Acquire` | Cliente HTTP isolado; não usado pelo runtime |
| `ActiveAssignment.job` e `destination` | `Assignment.Job` e `Assignment.Destination` | `leaseExpiresAt` é validado pelo cliente, mas descartado, pois não faz parte da struct atual |
| `CompletedExecution.result` | `Assignment.Completed` e `ExecutionOutcome{Result, Confirmed:true}` | `completedAt` permanece sob autoridade remota e não existe no resultado do domínio |
| `ExtractionJob.jobId` | `ExtractionJob.ID` | Mapeamento explícito; não serializar a struct Go diretamente como contrato público |
| `startNs`, `endNs`, `frameIntervalNs` | `VideoSegment.Start/End`, `ExtractionOptions.FrameInterval` | Conversão exata para `time.Duration`, sem alteração do domínio |
| Resultado enviado a `/complete` | `ExtractionResult` / `Coordinator.Complete` | Aceite só depois de resposta válida; perda da resposta mantém `Confirmed=false` |
| Consulta, renovação e falha | Métodos públicos `Lookup`, `Renew` e `Fail` do adapter, com tipos próprios | Fora das portas da aplicação; nenhuma lógica de lease no executor |

O adapter mapeia os desfechos preservando `ErrAttemptUnavailable`, `ErrAttemptObsolete` e a distinção entre erro de transporte e rejeição durável. As interfaces/lifecycle precisam de uma revisão própria antes de ligar renovação, consulta e falha ao executor. O cliente HTTP isolado não implementa recuperação distribuída, renovação automática nem repetições.

## Cliente HTTP do worker

Estado em 09/12/2026: implementado em `internal/adapters/coordination`, com testes externos em `tests/adapters/coordination` contra `httptest` e transportes simulados. Esses testes verificam o cliente; não são testes ponta a ponta, não usam endpoint Spring, autenticação real ou banco. O cliente não está ligado ao bootstrap, ao executor em execução real ou a um consumidor de mensagens.

| Aspecto | Comportamento implementado |
| --- | --- |
| Operações | `Acquire`/`Complete` implementam a porta `Coordinator`; `Lookup`, `Renew` e `Fail` são métodos do próprio adapter com `ExecutionSnapshot`, `Lease`, `FailureReport` e `RecordedFailure` |
| Configuração | `BaseURL`, `*http.Client`, `RequestTimeout` e `MaxResponseBytes` explícitos e obrigatórios, sem valores de produto embutidos; logger, tracer e meter opcionais |
| URL base | `https`, ou `http` apenas para IP literal de loopback em laboratório/testes; sem credenciais, query, fragmento, segmentos `.`/`..` ou caminho codificado |
| Autenticação | Não implementada. O consumidor precisa fornecer um `http.Client` com transporte autenticado; o cliente não inventa credenciais nem envia token no corpo. Sem esse transporte e sem a política de identidade, o cliente não habilita uso em runtime |
| Redirects e repetições | O `http.Client` fornecido é copiado, sem alteração; a cópia nunca segue redirects, o que também evita reenviar credenciais a outro destino. Não há retry, backoff ou replay automático |
| Prazo | `RequestTimeout` é aplicado por chamada sem estender prazo menor do chamador; cancelamento e valores do contexto chegam ao transporte |
| Serialização | DTOs próprios com tags JSON, inteiros `int64` decodificados diretamente (inclusive acima de `2^53`), IDs opacos sem trim, `versionId` vazio omitido e equivalente ao ausente; textos com UTF-8 inválido são rejeitados antes do envio; respostas com bytes inválidos ou escapes Unicode sem par válido também são rejeitadas, evitando alteração silenciosa |
| Validação de requisição | Regras do domínio (`ExtractionResult.Validate`, `ErrInvalidID`) antes de qualquer chamada |
| Validação de resposta 200 | Content type `application/json`, limite de bytes, campos desconhecidos, JSON adicional, campos obrigatórios por variante, campos de outra variante, enums, trechos, intervalo por modo, datas RFC 3339, IDs divergentes da solicitação, origem igual ao destino e regras do domínio |
| Confirmação | `Complete` só devolve `nil` quando `completed` contém exatamente o resultado enviado; `Fail` só devolve sucesso quando a falha registrada repete identidade, código e mensagem; `Renew` exige a mesma tentativa |
| Erros | `*coordination.Error` com operação, status e `ProblemCode` validado. `errors.Is` reconhece `ErrRejected` (4xx), `ErrOutcomeUncertain` (5xx, rede, timeout, cancelamento, status inesperado ou resposta 200 inválida), `ErrAttemptUnavailable` (409 `attempt_unavailable`/`job_not_eligible`) e `ErrAttemptObsolete` (409 `attempt_obsolete`). `detail` nunca é usado nem incluído no erro |
| Observabilidade | Um executor central gera span cliente `coordination.<operação>`, log estruturado em português e métricas `framoryx.app.coordination.requests` e `framoryx.app.coordination.duration`, somente com `operation` e `outcome`. 409 é registrado como rejeição em `INFO`; outros 4xx em `WARN`; falhas de integração em `ERROR`. Job/tentativa e os IDs de contexto disponíveis entram nos logs/spans, nunca nas labels das métricas. Não registra payload, `acquisitionKey`, resultado, credenciais ou corpo de erro remoto; detalhes arbitrários do erro de transporte ficam somente na cadeia de causas, não na mensagem formatada nem nos logs/spans do cliente |
| Propagação | `traceparent`/`tracestate` W3C e `x-correlation-id` pelo `tracecontext.InjectMessage` existente; o propagador global não é alterado. `x-request-id` não é enviado, pois o provedor gera o seu; o valor devolvido entra no log apenas se for UUID v4 |

Um erro com `ErrOutcomeUncertain` não prova rollback nem ausência de commit: o chamador deve reconciliar por consulta ou repetição deliberada da mesma operação, segundo a política de recuperação ainda pendente (D8). `Lookup` nunca autoriza processamento. Perder a resposta de `Renew` não prova extensão do lease.

Limitações conhecidas: `encoding/json` associa nomes de campos sem diferenciar maiúsculas e aceita chaves duplicadas, usando a última; essas variações não são rejeitadas. O prazo de lease devolvido por `Acquire` é validado e descartado pela porta atual. A política de timeout, o limite de resposta, a autenticação, a renovação periódica e a classificação de falhas continuam pendentes de definição antes de qualquer integração.

### Verificação local

Em 09/12/2026 passaram `go test -race -coverpkg=./internal/... -coverprofile=<arquivo-temporário> ./...`, `go vet ./...`, `gofmt` e o gate `scripts/ci/check-coverage.sh`: cobertura total de 96,06% (828/862 statements) e 96,41% no adapter de coordenação (457/474). Os testes usam servidores e transportes temporários, sem endpoint real, provedor de identidade ou APM remoto. Essa evidência não representa execução da CI remota ou integração ponta a ponta.

### Diferenças com a revisão Spring `0.1.1-draft`

A proposta do provedor mantém rotas e schemas desta versão e altera cabeçalhos: aceita `x-journal-id` e `x-session-id`, preserva `x-correlation-id` como string opaca (o worker envia apenas UUID v4), não aceita `x-request-id` do chamador e sempre gera o seu, e remove 409 da consulta. O cliente é compatível com essas regras: não envia `x-request-id`, não modela `journalId`/`sessionId` e trata um eventual 409 na consulta como rejeição sem significado de tentativa.

## Cenários de aceite para a implementação futura

| Cenário | Resultado exigido |
| --- | --- |
| Duas aquisições concorrentes com chaves distintas | Uma tentativa ativa; outra aquisição indisponível, sem execução paralela autorizada |
| Repetição da mesma aquisição após resposta perdida | Mesma atribuição com prazo vigente, sem extensão; se a autorização acabou, obsolescência |
| Repetição de aquisição após renovação concorrente | Mesma identidade/parâmetros e prazo renovado lido do serviço; não devolver lease antigo |
| Consulta sem chave de aquisição | Nenhuma criação, renovação ou transferência de execução |
| Renovação tardia ou de tentativa substituída | Rejeição; prazo nunca reativado ou reduzido |
| Confirmação duplicada idêntica após expiração | Mesmo resultado/instante, sem efeitos duplicados |
| Confirmação diferente ou de tentativa antiga | Conflito/obsolescência; um único resultado oficial |
| Falha duplicada e erro de limpeza após confirmação | Falha idêntica reconhecida; sucesso aceito não é rebaixado |
| Corrida entre nova conclusão e nova falha | Apenas um desfecho aceito atomicamente; outro obsoleto, sem reativação por renew |
| Queda entre upload, commit e resposta | Reconciliar estado/artefato, sem inferir execução exatamente uma vez |
| Inteiros acima de `2^53` e próximos de `MaxInt64` | Valores preservados e comparados exatamente em ambos os serviços |
| Trechos adjacentes e sobrepostos, intervalo zero por modo | Adjacência aceita; sobreposição rejeitada; regras do domínio preservadas |

Validar o OpenAPI e seus exemplos comprova consistência de representação. Concorrência, durabilidade, autorização, lease e recuperação precisam de testes contra a implementação e o banco escolhidos; um mock ou schema válido não comprova essas garantias.

## Próximo incremento

Definir identidade interna e transporte autenticado, valores de timeout e limite de resposta, política de reserva/renovação/recuperação e critérios de falha. Implementar os endpoints na contraparte Spring com testes transacionais e, então, executar o cliente contra ela antes de qualquer ligação ao runtime. Revisar as portas/lifecycle do executor para consulta, renovação e falha, e só depois implementar o consumidor real. Banco, broker, TTLs e limites operacionais não foram escolhidos por este documento.

Referências de representação: [OpenAPI 3.1.1](https://spec.openapis.org/oas/v3.1.1.html), [Problem Details RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) e [JSON/RFC 8259, interoperabilidade numérica](https://www.rfc-editor.org/rfc/rfc8259.html#section-6).

## Atualização de integração — 11/12/2026

O transporte mTLS está disponível no worker e o serviço de mídia implementa acquire, lookup e renew opt-in com identidade por URI SAN do certificado validado. Complete e fail permanecem internos no provedor. CorrelationId aceita IDs opacos válidos e journalId/sessionId são propagados a partir de contexto confiável. RequestId continua local; o cliente HTTP não o envia ao serviço. As descrições anteriores representam a proposta e o inventário de suas respectivas datas. O estado operacional e a prova cruzada pendente estão em [homologação](../homologacao.md).


## Consumo supervisionado — revisão 0.2.0-draft

`coordination.Supervisor` preserva o lease no `Reserve` e adapta as cinco operações à porta da aplicação. O cliente legado `Acquire` continua compatível com o executor isolado; o consumidor usa a reserva completa. Falha durável tem a representação `{kind: "failed", jobId, attemptId, failure: {code, message}, recordedAt}` em acquire e lookup; a resposta da operação fail mantém seu formato anterior, sem kind. Campos de estados incompatíveis são rejeitados.

A aplicação aceita um ACK somente com conclusão ou falha reconhecida pelo serviço. Respostas HTTP incertas são reconciliadas com o mesmo conteúdo, sem repetir processamento ou sobrescrever objeto. O runtime fornece transporte mTLS com CA e identidade explícitas; requestId é novo por entrega, e correlationId/journalId/sessionId e W3C são propagados pelo contexto confiável.

D7 e D8 foram confirmados: ACK após desfecho durável e nova tentativa automática após lease expirado, sob limite explícito no serviço. Uma chave de aquisição aleatória identifica a entrega corrente, sem ser chave de autorização nem derivar do messageId. O aceite técnico não comprova disponibilidade física do ZIP para download. Consulte a [ADR](../adrs/0001-consumo-supervisionado.md).
