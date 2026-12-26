# Preparação de homologação

## Estado verificável em 21/12/2026

O worker já consome RabbitMQ, coordena cinco operações com o serviço de mídia por mTLS, renova lease, processa vídeo com FFmpeg, grava ZIP no armazenamento local e confirma somente após desfecho durável. Essa composição é opt-in e exige `FRAMORYX_PROFILE=local`; o perfil padrão mantém o consumidor desligado. A jornada técnica completa está disponível em `make kind-test`, com PostgreSQL, RabbitMQ, mídia, worker e Grafana em pods efêmeros.

Há também provas isoladas do cliente, broker, processamento, imagem nas duas arquiteturas, extração manual no kind e ingestão OTLP no Compose. Cada prova tem escopo próprio. Nenhuma delas representa armazenamento S3, um ambiente HML provisionado, API pública ou disponibilidade de `ZipArchive` para usuários.

## Coordenação e identidade

O runtime fornece `mtls.NewClient` ao cliente de coordenação com CA, certificado/chave PEM, URL HTTPS, timeout e limite de resposta explícitos. Ele verifica a CA e o hostname do servidor. O serviço valida a única URI SAN do certificado folha e a allowlist do executor antes de divulgar estado. `acquire`, `lookup` e `renew` exigem habilitação HTTP; `complete` e `fail` exigem também `outcomes-enabled`.

A recuperação automática ocorre no acquire após expiração, sob lock e relógio PostgreSQL, com máximo de tentativas positivo explícito. ACK exige conclusão/falha reconhecida no serviço; quarentena exige mandatory e confirmação de publicação. A [ADR](adrs/0001-consumo-supervisionado.md) registra essas decisões já adotadas. Não estão pendentes de escolha; continuam pendentes os valores e ensaios de HML.

Correlation, journal e session vêm de metadados internos confiáveis e acompanham headers, contexto, logs e atributos dos spans. RequestId é gerado localmente por entrega; o serviço Spring gera o seu por requisição HTTP. IDs não concedem autorização. Valores sem espaços externos preservam continuidade entre AMQP e normalização HTTP.

## Critérios antes de habilitar HML

| Área | Preparação e evidência ainda necessárias |
|---|---|
| Imagem e chart | Publicar versões aprovadas e digest ECR real; substituir placeholders, mantendo aplicação desabilitada até a revisão |
| Runtime e objetos | Implementar/compor S3 e o perfil de execução correspondente; definir origem imutável, recibo e evidência de objeto; não ativar storage temporário como persistência HML |
| Metadados e banco | Preparar PostgreSQL/RDS, migrações, permissões, backup/restauração e disponibilidade conforme o ambiente |
| Mensageria | Configurar Amazon MQ, filas duráveis, TLS, credenciais e timeout de consumo real; provar reentrega e quarentena no broker escolhido |
| Identidade | Distribuir CA/certificados, allowlist e segredos; ensaiar rotação e rejeição de identidade indevida no ambiente |
| Recursos e prazos | Medir CPU, memória, scratch e duração com vídeos representativos; alinhar timeout de ACK, processing, HTTP, reconciliação, lease, margem e termination grace |
| Encerramento | Injetar queda/reinício durante trabalho e indisponibilidades; comprovar recuperação sem ACK antecipado, resultado obsoleto ou abandono silencioso |
| Observabilidade | Preparar coletor e ingestão de logs; consultar a jornada e erros no APM real, verificar exportação e controlar cardinalidade |
| Plataforma | Definir conta/região, rede, DNS, certificados e orçamento; revisar plano Terraform HML e autorização Argo CD antes de apply/deploy |
| Produto | Implementar as fronteiras públicas e disponibilidade do ZIP em etapa própria; aceite técnico não equivale a essas funcionalidades |

Terraform HML e chart compartilhado existem como código na [plataforma](https://github.com/Framoryx/framoryx-platform); isso não comprova apply, publicação de chart, imagem ECR ou implantação Argo CD. [deploy/config.yaml](../deploy/config.yaml) permanece desabilitado e com marcadores. O pool de extração previsto precisa de nós disponíveis antes do agendamento.

## Escala e evolução

Primeiro validar capacidade e recuperação no ambiente, depois escolher parâmetros de escala. KEDA e VPA não estão implementados; tamanho de vídeo não implica automaticamente escala vertical segura durante uma execução. Multicluster preparado por mapa Terraform não define malha, balanceamento entre clusters ou replicação de estado.

As bibliotecas compartilhadas de observabilidade e regras ArchUnit continuam no backlog. O domínio e a aplicação devem manter suas fronteiras, independentemente dessas bibliotecas.

## Referências

- [Arquitetura e diagramas](arquitetura.md)
- [Contrato de coordenação](contracts/extraction-coordination.md)
- [Execução e decisões](rfcs/0001-extraction-execution.md)
- [Configuração de implantação](../deploy/README.md)
- [Logs](logging.md) e [CI](ci.md)
