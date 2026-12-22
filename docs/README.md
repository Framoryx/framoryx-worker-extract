# Documentação do worker

A referência atual está na `develop`. Diagramas, guias e contratos descrevem o recorte implementado; os documentos distinguem preparação de HML e funcionalidades futuras.

| Documento | Finalidade |
|---|---|
| [Arquitetura](arquitetura.md) | Fronteiras, containers locais, componentes, sequência e fontes do desenho |
| [Consumo coordenado](consumo-local.md) | RabbitMQ, coordenação mTLS e parâmetros operacionais |
| [Kubernetes local](kubernetes-local.md) | Jornada coordenada automatizada, extração manual e limpeza |
| [Armazenamento local](local-storage.md) | Perfil, importação de vídeos e recuperação de ZIPs |
| [Processamento](processamento-local.md) | Seleção temporal, formatos e limites do adapter FFmpeg |
| [Coordenação HTTP](contracts/extraction-coordination.md) | Semântica e correspondência do contrato com a implementação |
| [OpenAPI](contracts/extraction-coordination.openapi.yaml) | Representação dos cinco endpoints internos, exemplos e erros |
| [ADR 0001](adrs/0001-consumo-supervisionado.md) | ACK durável, lease, recuperação e quarentena |
| [RFC 0001](rfcs/0001-extraction-execution.md) | Responsabilidades, decisões e evolução da execução |
| [Logs](logging.md) | Campos JSON, rastreabilidade, proteção e eventos |
| [CI](ci.md) | Jobs, artefatos, gates e limites das evidências |
| [Implantação](../deploy/README.md) | Valores do chart e pré-requisitos do ambiente |
| [Homologação](homologacao.md) | Critérios ainda necessários antes do deploy |
| [Componentes de terceiros](../THIRD_PARTY_NOTICES.md) | Proveniência e licenças da imagem |

O [README](../README.md) apresenta os comandos de entrada. Diagramas locais não versionados e protótipos não substituem estas referências nem aprovam decisões pendentes.
