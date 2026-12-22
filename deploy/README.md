# Configuração de implantação

O arquivo [config.yaml](config.yaml) sobrescreve os valores do chart compartilhado workload, versão 0.2.0, mantido em Framoryx/framoryx-platform. A configuração do worker permanece neste repositório; os manifests reutilizáveis ficam no chart.

## Estado inicial

A implantação está desabilitada. A conta 000000000000, a região do endereço ECR e o digest formado por zeros são marcadores a substituir pelos dados reais e pelo digest de uma imagem aprovada. O destino hml-1 e o namespace framoryx-hml precisam existir e ser autorizados no Argo CD. Esta entrega não provisiona AWS.

O executável compõe consumo, processamento FFmpeg, armazenamento local e coordenação mTLS quando o perfil local e a flag de consumo estão habilitados. A composição HML com S3 e Amazon MQ continua pendente; esta configuração não habilita o consumidor. O Service, as rotas, as probes e o HPA permanecem desabilitados. O worker atual não oferece endpoint HTTP; definir uma probe HTTP fictícia impediria sua operação.

Os recursos reproduzem a referência local existente, suficiente apenas para orientar a configuração da versão atual. Medir CPU, memória e disco temporário com vídeos representativos antes de habilitar processamento ou escala em HML. O prazo de encerramento é 30 segundos; drain, lease e recuperação precisam de validação com os prazos e dependências de HML; a prova local não define essa capacidade.

## Preparação do ambiente

Fornecer o endpoint OTLP real no ConfigMap antes da habilitação. O protocolo inicial é http/protobuf. TLS e confiança do coletor precisam seguir a configuração do ambiente. Credenciais e certificados devem ser fornecidos por referências a Secrets, como já ocorre no laboratório coordenado.

A identidade mTLS do cliente de coordenação exige arquivos PEM de CA, certificado e chave, além do endpoint HTTPS do mídia. O chart suporta referências de montagem; o bootstrap local já consome essa configuração, mas os valores de HML precisam ser fornecidos pelo ambiente. A ServiceAccount é preparada sem montagem automática de token; autorização AWS e acesso a S3 serão definidos pela plataforma.

## Evolução

Antes de deployment.enabled=true, publicar a versão do chart, atualizar imagem e destino, configurar observabilidade e validar os manifests. A conclusão funcional do processamento e os critérios de HML estão em [homologação](../docs/homologacao.md). ACK após desfecho durável, renovação supervisionada e recuperação limitada já estão definidos. O uso de Amazon MQ exige composição e ensaio próprios, incluindo timeout de consumo e topologia durável.

A CI de configuração usa o workflow compartilhado da plataforma fixado em uma revisão Git. Ao atualizar o chart, atualize a revisão do workflow e platform-ref juntos. Essa validação também renderiza a configuração ativa em memória, mesmo quando a implantação está desabilitada.

## Perfil de armazenamento local

Os valores em [local/config.yaml](local/config.yaml) habilitam `FRAMORYX_PROFILE=local` e definem `/tmp/framoryx` como raiz no volume temporário do chart. A implantação permanece desabilitada e usa imagem/digest de exemplo. A configuração de homologação em `config.yaml` permanece separada. O [guia de armazenamento local](../docs/local-storage.md) detalha o acesso a fontes e ZIPs e a duração dos arquivos.


## Agendamento e disco temporário

A configuração HML seleciona os nós com framoryx.io/workload=extraction e tolera o taint correspondente NoSchedule. O Terraform inicialmente mantém esse grupo com zero nós; habilitar o workload exige capacidade disponível nesse grupo. A configuração local mantém nodeSelector vazio e tolerations vazias para funcionar sem pool dedicado.

Requests de ephemeral-storage usam 1 GiB e limits usam 2 GiB. O volume scratch tem limite de 1 GiB, deixando parte do limite total para logs e camada gravável. Esses valores iniciais são propostas para medição, sem alterar limites de produto. O esgotamento de disco pode provocar eviction e perda de arquivos temporários do pod.

A atualização para o chart 0.2.0 requer atualizar a revisão fixa do workflow compartilhado em conjunto. A imagem continua ilustrativa e deployment.enabled permanece false.
