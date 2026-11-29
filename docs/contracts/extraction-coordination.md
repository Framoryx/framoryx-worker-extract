# Contrato de coordenação de extrações

Estado: proposta revisável, versão `0.1.0-draft`, 28/11/2026. A elaboração do transporte HTTP foi autorizada; este documento não afirma que o serviço Spring ou um adapter HTTP já existem. Rotas, payloads e códigos ainda serão avaliados antes da implementação. A [especificação OpenAPI 3.1.1](extraction-coordination.openapi.yaml) descreve a representação; este documento descreve as garantias transacionais e de concorrência que um schema não demonstra.

O [RFC 0001](../rfcs/0001-extraction-execution.md) continua sendo a referência das responsabilidades. O serviço de negócio é a autoridade dos metadados, das tentativas e do relógio. O worker lê o vídeo, produz e envia o ZIP por suas portas; ele solicita ao serviço o aceite do resultado e não escreve diretamente nas tabelas de negócio. Não há transação distribuída entre banco, armazenamento e broker.

## Repositórios e serviço Spring

O inventário da organização acessível em 28/11/2026 encontrou somente `framoryx-worker-extract`. Não foi encontrado repositório Spring na organização ou no workspace. Este incremento não cria um novo repositório nem escolhe sua estrutura de build.

| Informação | Worker Go | Contraparte Spring |
| --- | --- | --- |
| Repositório | [Framoryx/framoryx-worker-extract](https://github.com/Framoryx/framoryx-worker-extract) | Não encontrado; `framoryx-srv-media` é somente um nome sugerido |
| Papel | Orquestrar processamento e manipular os bytes por portas | Autoridade proposta dos metadados de vídeos/ZIPs, jobs e tentativas |
| Stack | Go, domínio e aplicação independentes de SDKs externos | Spring Framework é escolha do projeto; Java ou Kotlin e respectivas versões ainda precisam ser definidos |
| Persistência de negócio | Não possui escrita direta nas tabelas da contraparte | Persiste atribuição, estado, resultado e intenção de efeitos duráveis; banco e ferramenta de migração pendentes |
| HTTP interno | Futuro adapter para `Coordinator` e ciclo de vida | Futuro provedor das cinco operações desta proposta |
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
| `AcquisitionRequest` | `ExecutionRequest{JobID, AcquisitionKey}` / `Coordinator.Acquire` | Nenhum cliente HTTP implementado |
| `ActiveAssignment.job` e `destination` | `Assignment.Job` e `Assignment.Destination` | `leaseExpiresAt` é metadado novo da proposta; não faz parte da struct atual |
| `CompletedExecution.result` | `Assignment.Completed` e `ExecutionOutcome{Result, Confirmed:true}` | `completedAt` permanece sob autoridade remota e não existe no resultado do domínio |
| `ExtractionJob.jobId` | `ExtractionJob.ID` | Mapeamento explícito; não serializar a struct Go diretamente como contrato público |
| `startNs`, `endNs`, `frameIntervalNs` | `VideoSegment.Start/End`, `ExtractionOptions.FrameInterval` | Conversão exata para `time.Duration`, sem alteração do domínio |
| Resultado enviado a `/complete` | `ExtractionResult` / `Coordinator.Complete` | Aceite só depois de resposta válida; perda da resposta mantém `Confirmed=false` |
| Consulta, renovação e falha | Necessidades do ciclo de vida proposto | Ainda não há métodos dessas operações nas portas nem lógica de lease no executor |

Um futuro adapter de `Coordinator` deve mapear os desfechos preservando `ErrAttemptUnavailable`, `ErrAttemptObsolete` e a distinção entre erro de transporte e rejeição durável. As interfaces/lifecycle precisam de uma revisão própria antes de ligar renovação, consulta e falha ao executor. Um adapter HTTP isolado não implementará recuperação distribuída ou todas as cinco operações automaticamente.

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

Avaliar esta proposta e definir nome/local do repositório Spring, linguagem/build/versões, banco/migrações, identidade interna, política de reserva/recuperação e critérios de falha. Depois, implementar a contraparte com testes transacionais antes do cliente HTTP e do consumidor real. Banco, broker, TTLs e limites operacionais não foram escolhidos por este documento.

Referências de representação: [OpenAPI 3.1.1](https://spec.openapis.org/oas/v3.1.1.html), [Problem Details RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) e [JSON/RFC 8259, interoperabilidade numérica](https://www.rfc-editor.org/rfc/rfc8259.html#section-6).
