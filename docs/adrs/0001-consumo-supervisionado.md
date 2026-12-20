# ADR 0001 — Consumo supervisionado e confirmação durável

Estado: aceita em 20/12/2026. Composição inicial limitada ao perfil local, desligada por padrão.

O serviço de mídia controla tentativas, reservas e metadados no PostgreSQL. O worker executa FFmpeg, grava o arquivo no storage selecionado e pede o aceite do desfecho por HTTP com mTLS. Identificadores de rastreabilidade acompanham contexto, logs e spans; não autorizam tentativas.

O ACK ocorre após conclusão ou falha persistida e reconhecida pelo serviço. Uma duplicata terminal é confirmada sem repetir processamento. Para mensagens inválidas, o worker publica o conteúdo em uma fila de quarentena durável previamente configurada, exige roteamento mandatory e publisher confirm, e só então confirma a entrega original. Falha nessa publicação mantém o original sem ACK. O consumidor não cria topologia e a inspeção passiva não comprova durabilidade: a configuração das filas deve garanti-la.

Cada entrega recebe uma chave de aquisição aleatória, mantida nas repetições em memória. O messageId permanece a identidade do aviso. Resposta perdida de conclusão é reconciliada por consulta ou repetição do mesmo resultado, sem processar ou gravar novamente. Perda de autorização cancela o processamento; o serviço rejeita transições de tentativas substituídas.

A recuperação de interrupções ocorre automaticamente no acquire após expiração, sob lock do job e relógio do banco. O máximo de tentativas é explícito, positivo e inclui a primeira. Cada recuperação tem outro attemptId e destino; o histórico é preservado. Esgotamento é uma falha durável, reconhecível por redelivery. Falha técnica reportada é terminal nesta etapa; não há repetição automática geral de falhas.

Quando não há desfecho reconhecido, o consumidor aguarda um intervalo explícito e encerra a sessão sem ACK. O supervisor de processos deve reiniciar o worker. Isso evita requeue imediato em laço. A mensagem permanece disponível para recuperação; uma aquisição obsoleta isoladamente não é um desfecho terminal.

Timeout de processamento, reconciliação, chamadas HTTP, renovação, margem de lease e atraso do consumidor são configurações operacionais, sem valores de produto implícitos. O orçamento combinado deve ser menor que o timeout efetivamente configurado no broker. O valor informado ao worker não altera nem verifica a configuração remota. Heartbeat AMQP e renovação de lease não estendem esse timeout.

O perfil local admite AMQP sem TLS para laboratório e mantém mTLS na coordenação. HML, S3 e disponibilidade pública do ZIP ficam para incrementos próprios. O aceite técnico de metadados não cria `ZipArchive`, URL, compartilhamento, expiração ou acesso de usuário.
