# Armazenamento local por perfil

O perfil local permite carregar vídeos e recuperar ZIPs usando arquivos dentro do container. A configuração seleciona as implementações locais das portas de origem e destino do executor.

| Variável | Valor local | Finalidade |
| --- | --- | --- |
| `FRAMORYX_PROFILE` | `local` | Selecionar o armazenamento em filesystem |
| `FRAMORYX_LOCAL_STORAGE_ROOT` | `/tmp/framoryx` | Definir a raiz gravável dentro do container |

A raiz contém `sources` para os vídeos importados e `archives` para os resultados gravados pela porta de armazenamento. Os objetos são identificados por bucket, key e version opcional. Esses valores precisam ser os mesmos usados na atribuição da coordenação. A implementação resolve a referência para um nome interno determinístico; os comandos de acesso devem usar a referência completa.

O perfil local precisa de uma raiz gravável. O perfil padrão conserva o bootstrap existente, e um perfil desconhecido deve impedir a inicialização. A integração com S3 permanece pendente.

## Preparar no Kubernetes local

O Deployment de [Kubernetes local](../deploy/k8s/local/worker-deployment.yaml) habilita o perfil e monta um `emptyDir` em `/tmp`, com permissões para o usuário não privilegiado do worker. Construa e carregue a imagem atualizada e siga o [guia do kind](kubernetes-local.md).

Para carregar um vídeo já existente no host, execute na raiz do repositório com o kubeconfig local configurado.

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker exec -i deployment/worker-extract -- \
  /usr/local/bin/framoryx-worker-extract local-storage import-source \
  --bucket videos-local --key originals/video-1.mp4 < ./video-1.mp4
```

Para verificar o original, use a mesma referência.

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker exec deployment/worker-extract -- \
  /usr/local/bin/framoryx-worker-extract local-storage get-source \
  --bucket videos-local --key originals/video-1.mp4 > ./video-1-recuperado.mp4
```

Quando o executor tiver gravado um ZIP, exporte-o com o bucket/key de destino da tentativa.

```sh
kubectl --context kind-framoryx-worker-local -n framoryx-worker exec deployment/worker-extract -- \
  /usr/local/bin/framoryx-worker-extract local-storage get-archive \
  --bucket archives-local --key attempts/attempt-1.zip > ./attempt-1.zip
```

Acrescente `--version` quando a referência tiver uma versão. A imagem usa `scratch`, então o acesso é feito pelo próprio executável. Os comandos exportam os bytes pela saída padrão; mantenha o terminal sem TTY para preservar os arquivos binários. Confira o código de saída antes de usar o arquivo redirecionado, pois o shell pode criar um arquivo vazio quando a exportação falhar.

O `emptyDir` permanece durante reinícios do container no mesmo pod. A recriação ou remoção do pod descarta os vídeos e ZIPs. Copie os resultados necessários para o host antes de atualizar ou remover o Deployment. Com múltiplas réplicas, cada pod possui arquivos próprios; este laboratório mantém uma réplica.

## Preparar no Docker Compose

O overlay local é explícito. Execute os dois arquivos em cada comando.

```sh
docker compose -f compose.yaml -f compose.local-storage.yaml config --quiet
docker compose -f compose.yaml -f compose.local-storage.yaml up --build --detach --wait --wait-timeout 240

docker compose -f compose.yaml -f compose.local-storage.yaml exec -T worker \
  /usr/local/bin/framoryx-worker-extract local-storage import-source \
  --bucket videos-local --key originals/video-1.mp4 < ./video-1.mp4

docker compose -f compose.yaml -f compose.local-storage.yaml exec -T worker \
  /usr/local/bin/framoryx-worker-extract local-storage get-archive \
  --bucket archives-local --key attempts/attempt-1.zip > ./attempt-1.zip
```

O overlay monta `/tmp` em `tmpfs` com UID/GID 65532. Seu conteúdo consome memória e é descartado quando o container para. Use arquivos de teste compatíveis com a memória disponível. O Compose padrão continua com o perfil padrão quando o overlay é omitido.

## Configuração pelo chart compartilhado

O arquivo [deploy/local/config.yaml](../deploy/local/config.yaml) contém os valores locais para o chart `workload` 0.2.0. Ele mantém a implantação desabilitada e imagem/digest de exemplo. Substitua a imagem pelo digest válido, registre o cluster/destino e forneça os componentes locais antes de habilitar a implantação. Esse arquivo é separado da configuração de homologação em `deploy/config.yaml`.

A raiz `/tmp/framoryx` fica dentro do volume `scratch` do chart. O tamanho inicial de 1 GiB é uma configuração técnica do volume, ajustável em `scratch.sizeLimit`. CPU, memória e disco precisam ser medidos com os vídeos usados no teste; esses valores não definem limites do produto.

## Estado da validação do fluxo

Importar um vídeo valida a entrada no armazenamento local e exportar um objeto valida sua leitura. A geração real do ZIP ainda depende do adapter de processamento e da ligação do consumidor ao executor. A habilitação deste perfil prepara os diretórios e o acesso aos arquivos. O bootstrap atual ainda aguarda trabalhos e a execução completa da extração permanece uma etapa de integração.

As gravações preservam referências existentes. Uma repetição com os mesmos bytes é idempotente; conteúdo diferente para a mesma referência deve ser rejeitado. Uma falha de processamento ou de escrita exige verificar o erro, sem considerar um arquivo parcial como resultado concluído.

A CI possui um job separado para iniciar a imagem real com o overlay local, importar/exportar bytes binários e verificar a rejeição de conflito. O teste do executor verifica a geração e leitura de um ZIP usando um processador de teste.


O chart 0.2.0 permite declarar ephemeral-storage e agendamento. No arquivo local, o worker pede 1 GiB de disco temporário e limita o total a 2 GiB, com scratch limitado a 1 GiB. NodeSelector e tolerations permanecem vazios. Esses recursos de disco se aplicam ao emptyDir em disco do Kubernetes; o tmpfs do overlay Compose consome memória.
