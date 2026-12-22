# Arquitetura do worker de extração

Revisão: 21/12/2026. A visão descreve a implementação disponível na `develop`; não representa um ambiente AWS implantado. Os diagramas Mermaid são fontes versionadas e renderizáveis no GitHub. A visão de contexto do produto e a autoridade dos metadados pertencem ao [serviço de mídia](https://github.com/Framoryx/framoryx-srv-media/blob/develop/docs/arquitetura.md).

## Estado e responsabilidades

| Fronteira | Implementado e verificável | Limite |
|---|---|---|
| Domínio | Job, vídeo, tentativa, referência de objeto, modos, trechos, opções e resultado | Biblioteca padrão Go; não consulta vídeo, banco ou broker |
| Aplicação | Executor por portas e supervisão de reserva, renovação e reconciliação | Não importa SDK AMQP, cliente HTTP ou FFmpeg |
| Entrada | Consumidor RabbitMQ com prefetch 1 e ACK manual | Opt-in apenas no perfil local; filas previamente configuradas |
| Processamento | FFmpeg/ffprobe reais, PNG/JPEG, amostragem ou todos os frames e ZIP | Limites operacionais explícitos; suporte restrito aos containers/codecs testados |
| Objetos | Filesystem local para vídeo e ZIP, com acesso pelo executável | Sem adapter S3; dados do pod são temporários |
| Coordenação | Cinco operações HTTP com mTLS e identidade por URI SAN autorizada | Serviço de mídia é único escritor de metadados e autoridade do relógio |
| Observabilidade | Logs JSON, contexto e atributos de spans; métricas/traces OTLP | Sem exportador de logs ou coleta automática stdout → Loki |
| Execução | Host, containers e laboratório coordenado kind | Helm HML desabilitado, sem imagem ECR real ou deploy AWS |

O resultado técnico aceito não cria disponibilidade pública, `ZipArchive`, URL, compartilhamento ou expiração. Logs e recibos de storage não substituem o estado persistido no serviço de mídia. Não há garantia de execução exatamente uma vez nem transação distribuída.

## Containers — jornada técnica no kind

As relações contínuas existem no laboratório automatizado. O teste prepara fixtures técnicas, não simula uma API pública de solicitação. PostgreSQL e RabbitMQ são dependências descartáveis; Grafana reúne os componentes LGTM locais.

```mermaid
flowchart LR
    test["Validador local ou CI<br/>Fixtures e verificações"]
    subgraph cluster["Cluster kind efêmero — serviços ClusterIP"]
        media["Serviço de mídia<br/>Spring — autoridade de metadados"]
        pg[("PostgreSQL<br/>Jobs, tentativas, desfechos e outbox")]
        mq["RabbitMQ<br/>Fila de avisos e quarentena"]
        worker["Worker Go<br/>Consumo e execução supervisionada"]
        files[("Volumes temporários do worker<br/>Vídeos, ZIPs e scratch")]
        grafana["Grafana LGTM<br/>Métricas e traces por OTLP"]
        media -->|"JDBC e transações"| pg
        media -->|"Outbox, mandatory e confirm"| mq
        mq -->|"Entrega AMQP; ACK manual"| worker
        worker -->|"HTTPS com mTLS<br/>Acquire, lookup, renew, complete, fail"| media
        worker -->|"Ler vídeo e gravar ZIP"| files
        media -->|"OTLP"| grafana
        worker -->|"OTLP"| grafana
    end
    test -->|"Preparar fixtures e consultar banco via kubectl"| pg
    test -->|"Validar HTTP por port-forward loopback"| media
    test -->|"Recuperar ZIP por kubectl exec"| worker
```

O teste usa namespace e kubeconfig dedicados, Secrets/PKI efêmeros e importação da origem por init container antes de iniciar o consumidor. Ao concluir ou falhar, remove o cluster, port-forwards, tags auxiliares e PKI próprios. Nenhum serviço precisa de Ingress ou NodePort nesse fluxo.

## Componentes — portas e direção das dependências

As setas de implementação dos adapters apontam para as interfaces da aplicação. A composição concreta fica no bootstrap; domínio e aplicação não conhecem os adapters.

```mermaid
flowchart TB
    main["cmd + internal/platform/processing<br/>Composição, contexto e telemetria"]
    amqp["Adapter RabbitMQ + decoder de despacho"]
    handler["application/processing.Handler<br/>Lease e reconciliação"]
    executor["application/extraction.Executor<br/>Abrir, processar, gravar e confirmar"]
    domain["domain/extraction<br/>Regras e modelos"]
    coordPort["processing.Coordinator<br/>Reserve, renew, lookup, complete, fail"]
    ioPorts["Portas de extração<br/>Coordinator, SourceStorage,<br/>ArchiveProcessor, ArchiveStorage"]
    remote["coordination.Supervisor + cliente HTTP<br/>Transporte mTLS"]
    source["Adapters localstorage e FFmpeg"]
    main --> amqp
    main --> handler
    main --> remote
    main --> source
    amqp --> handler
    handler --> coordPort
    handler --> executor
    executor --> ioPorts
    executor --> domain
    handler --> domain
    remote -.->|"Implementa"| coordPort
    remote -.->|"Cliente legado implementa Coordinator"| ioPorts
    source -.->|"Implementam portas de bytes e processamento"| ioPorts
```

O handler fixa a atribuição e reutiliza o executor; a ponte `assignedCoordinator` evita uma segunda aquisição. O executor não assume renovação, reconciliação ou política de ACK. As regras de [consumo supervisionado](adrs/0001-consumo-supervisionado.md) complementam a execução por portas, sem deslocar regras para o transporte.

## Sequência — conclusão reconhecida antes do ACK

```mermaid
sequenceDiagram
    participant MQ as RabbitMQ
    participant W as Worker supervisionado
    participant M as Serviço de mídia
    participant DB as PostgreSQL
    participant F as FFmpeg e armazenamento local
    MQ->>W: Aviso com jobId e contexto
    W->>M: Acquire com chave aleatória da entrega por mTLS
    M->>DB: Transação: reservar ou reconhecer desfecho
    DB-->>M: Tentativa, destino e prazo ou estado terminal
    M-->>W: Atribuição ou desfecho persistido
    alt Job já encerrado
        W->>MQ: ACK sem processamento
    else Reserva ativa
        par Processamento limitado
            W->>F: Ler vídeo, selecionar frames, gerar e armazenar ZIP
            F-->>W: Referência e medidas do resultado
        and Renovação periódica
            W->>M: Renew da mesma tentativa
            M->>DB: Validar tentativa e lease pelo relógio do banco
            M-->>W: Prazo vigente
        end
        W->>M: Complete com o resultado
        M->>DB: Transação: validar posse e persistir desfecho
        DB-->>M: Commit
        alt Resposta reconhecida
            M-->>W: Mesmo resultado aceito
            W->>MQ: ACK
        else Resposta incerta
            W->>M: Lookup ou repetição do mesmo desfecho
            Note over W,F: Não repetir processamento nem gravação
            M-->>W: Evidência durável, se reconciliada
            Note over W,MQ: Sem evidência: aguardar e encerrar sessão sem ACK
        end
    end
```

O diagrama mostra a conclusão. Uma falha técnica reconhecida também permite ACK; falha reportada é terminal nesta versão. Perda de garantia do lease cancela o processamento. Na redelivery, uma nova aquisição pode recuperar a execução expirada até o máximo explícito do serviço; uma tentativa antiga não substitui a atual. Mensagens inválidas seguem outra rota: publicação durável e roteada em quarentena antes do ACK original.

## Implantação e critérios pendentes

O [chart compartilhado](https://github.com/Framoryx/framoryx-platform/blob/develop/docs/arquitetura.md) usa valores por aplicação; o código de infraestrutura permanece no repositório de plataforma. O worker usa o contrato de chart `0.2.0`, enquanto mídia e autenticador ainda usam `0.1.0`. O mapa de clusters Terraform prepara múltiplos EKS, mas não implementa balanceamento entre clusters, mesh ou recuperação multicluster.

Antes de HML: implementar S3 e evidências de objetos, fornecer imagem/digest e segredos reais, compor o runtime fora do perfil local, preparar Amazon MQ e certificados, alinhar prazos, medir vídeos representativos e ensaiar falhas/encerramento. KEDA, VPA, bibliotecas compartilhadas de observabilidade e ArchUnit continuam no backlog. Consulte [homologação](homologacao.md).

## Fontes e manutenção

- [Bootstrap](../cmd/main.go), [composição](../internal/platform/processing/runtime.go), [portas supervisionadas](../internal/application/processing/ports.go) e [executor](../internal/application/extraction/).
- [Contrato HTTP/OpenAPI](contracts/extraction-coordination.md), [ADR](adrs/0001-consumo-supervisionado.md) e [RFC](rfcs/0001-extraction-execution.md).
- [Manifestos coordenados](../deploy/k8s/coordinated/resources.json), [validador kind](../scripts/ci/check-kind-coordinated.py) e [workflow](../.github/workflows/ci.yml).

Mudanças de porta, transporte, responsabilidade ou comportamento devem atualizar o desenho e o contrato correspondente no mesmo incremento. Testes unitários, execução integrada e provisão HML são evidências distintas; um diagrama não comprova nenhuma delas por si só.
