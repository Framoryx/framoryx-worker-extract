# Preparação de homologação

## Estado verificável

O worker tem domínio, orquestração por portas, decoder da mensagem de despacho, cliente de coordenação e transporte mTLS. O executável atual inicializa observabilidade e aguarda encerramento. A execução no cluster ainda precisa da ligação entre consumo, coordenação, processamento e armazenamento.

A CI valida PRs e pushes para develop e main com os mesmos jobs. Os manifests em deploy/k8s/local são uma prévia local.

## Integração com o serviço de mídia

O pacote internal/platform/mtls fornece NewClient com Config contendo ServerCAFile, ClientCertificateFile e ClientKeyFile. Os arquivos PEM devem ser montados pelo ambiente. O cliente verifica a CA e o hostname do servidor e apresenta a identidade do worker. O resultado deve ser fornecido em coordination.Config.HTTPClient, junto da URL HTTPS, timeout e limite de resposta explícitos.

O serviço Spring disponibiliza acquire, lookup e renew por habilitação explícita. Sua allowlist exige a única URI SAN do certificado folha. Complete e fail continuam internos no serviço. O cliente Go já representa essas operações futuras; o runtime deve respeitar o subconjunto disponível.

Os testes isolados de cada implementação não comprovam o handshake entre as duas implementações. A prova cruzada permanece um critério para homologação.

Correlation, journal e session são extraídos de origem confiável e propagados em headers canônicos, logs e spans. RequestId é local à tentativa; o serviço Spring gera o próprio requestId. Espaços externos preservados em headers AMQP podem ser normalizados pelo transporte HTTP. A operação deve usar IDs sem espaços externos para continuidade entre os transportes.

## Contrato operacional para os manifests

| Componente | Preparação necessária | Evidência antes da promoção |
| --- | --- | --- |
| Imagem | Digest imutável e build aprovado | Scan e execução da mesma imagem |
| Coordenação | URL HTTPS, timeout e limite de resposta | Lookup real e handshake com o serviço de mídia |
| Identidade | CA, certificado/chave e URI SAN autorizada | Certificado indevido rejeitado e rotação ensaiada |
| Mensageria | Conexão, topologia e confiança da origem | Reentrega e recuperação sem perder job aceito |
| Processamento | Adapters de extração/ZIP e armazenamento | Vídeo de teste gera resultado verificável |
| Recursos | CPU, memória e disco temporário medidos | Vídeos representativos dentro da capacidade |
| Encerramento | Drain, lease e prazo do pod alinhados | Reinício com job em andamento recuperável |
| Observabilidade | Coletor OTLP e logs estruturados | Jornada entre mídia e worker visível |

A política de ACK, recuperação após lease e classificação de falhas precisa ser aprovada antes de ligar o consumo. A renovação automática também depende da integração com o ciclo de execução.

## Sequência proposta

Primeiro comprovar mTLS Go–Spring, depois completar armazenamento, processamento e desfechos. A infraestrutura de homologação depende das escolhas de conta/região, rede, Kubernetes, banco, broker, DNS, segredos e certificados. Terraform e overlay de homologação devem ser revisados a partir dessas definições e de um orçamento explícito.

KEDA continua uma opção para avaliação após medir o consumo e validar recuperação/encerramento.

## Referências

- [Contrato de coordenação](contracts/extraction-coordination.md)
- [Fluxo de execução e decisões pendentes](rfcs/0001-extraction-execution.md)
- [Esquema de logs](logging.md)
