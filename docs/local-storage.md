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

Acrescente `--version` quando a referência tiver uma versão. Use o próprio executável para acessar as referências completas dos objetos. Os comandos exportam os bytes pela saída padrão; mantenha o terminal sem TTY para preservar os arquivos binários. Confira o código de saída antes de usar o arquivo redirecionado, pois o shell pode criar um arquivo vazio quando a exportação falhar.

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

## Extração manual no host

O comando `local-extract` abre o vídeo previamente importado, executa FFmpeg/ffprobe e grava o ZIP no armazenamento local. Ele exige perfil local e não cria job, tentativa ou confirmação no serviço de mídia. A imagem inclui FFmpeg/ffprobe no PATH. Os comandos desta seção mostram a alternativa no host, usando as ferramentas de teste isoladas ou executáveis compatíveis. Para o pod, consulte o [guia Kubernetes](kubernetes-local.md#extrair-um-vídeo-próprio-no-pod).

```sh
go build -o /tmp/framoryx-worker-extract ./cmd
FFMPEG_PREFIX=/tmp/framoryx-ffmpeg bash scripts/ci/build-ffmpeg.sh
mkdir -p /tmp/framoryx-local/scratch

export FRAMORYX_PROFILE=local
export FRAMORYX_LOCAL_STORAGE_ROOT=/tmp/framoryx-local/storage

/tmp/framoryx-worker-extract local-storage import-source \
  --bucket videos-local --key originals/video-1.mp4 < ./video-1.mp4

/tmp/framoryx-worker-extract local-extract \
  --source-bucket videos-local --source-key originals/video-1.mp4 \
  --archive-bucket archives-local --archive-key manual/execution-1.zip \
  --mode sampling --frame-interval 500ms --image-format png \
  --segment 0s:2s \
  --ffmpeg /tmp/framoryx-ffmpeg/bin/ffmpeg \
  --ffprobe /tmp/framoryx-ffmpeg/bin/ffprobe \
  --workspace /tmp/framoryx-local/scratch \
  --max-input-bytes 67108864 --max-frames 100 --timeout 30s

/tmp/framoryx-worker-extract local-storage get-archive \
  --bucket archives-local --key manual/execution-1.zip > ./execution-1.zip
```

O exemplo exige um vídeo com trecho válido de pelo menos dois segundos, nos formatos/codecs suportados pelo build. Os valores de bytes, frames e prazo acima são configurações operacionais do laboratório, não limites do produto. Ajuste-os ao vídeo e à capacidade de disco/memória. O workspace precisa existir e ser gravável; o comando remove somente os temporários que ele próprio cria dentro desse diretório.

Para extrair todos os frames, use `--mode all_frames` e omita `--frame-interval` ou informe `0s`. Repita `--segment` para trechos ordenados e sem sobreposição. `--source-version` e `--archive-version` são opcionais; quando informados, fazem parte da referência completa na importação, extração e recuperação. `--ffmpeg` e `--ffprobe` podem ser omitidos se os executáveis estiverem no PATH. Perfil, origem, destino, modo, formato, trechos, workspace, limites positivos e prazo positivo são obrigatórios.

Em sucesso, `stdout` contém uma linha JSON com `bucket`, `key`, `versionId` quando presente, `frameCount`, `archiveSizeBytes` e `processingDurationMs`. Os logs estruturados ficam em `stderr`, com o contexto de rastreabilidade do comando. A duração informada cobre o processador; não inclui a gravação do objeto. Não há SDK/exportação de telemetria inicializados pelo comando manual nem status de negócio confirmado nesse recibo técnico.

Falhas de processamento, limite, cancelamento e conflito retornam código diferente de zero, sem recibo de sucesso. As fontes são preservadas, os handles são fechados e a limpeza dos temporários é tentada. O destino não é sobrescrito: bytes iguais são aceitos e conteúdo diferente retorna conflito. Use destino exclusivo por execução, pois igualdade binária entre builds não é garantida. Se a gravação foi concluída e houve cancelamento tardio, falha na emissão do recibo ou erro de limpeza depois, o objeto permanece: consulte a referência antes de repetir. Falhas de escrita em stdout podem deixar um fragmento de JSON; verifique sempre o código de saída.

## Estado da validação e encerramento

A suíte usa FFmpeg real para importar vídeo, executar `local-extract`, abrir o ZIP e recuperar o objeto. Isso valida a extração manual com armazenamento local. A jornada técnica serviço de mídia → RabbitMQ → worker → desfecho/ZIP já está ligada ao bootstrap quando o consumidor é habilitado no perfil local e pode ser testada por `make kind-test`. Sem a flag de consumo, o processo aguarda encerramento. Os manifests manuais mantêm o consumidor desligado.

A imagem já contém as ferramentas para extração manual no Kubernetes. A CI valida separadamente o runtime final em amd64/arm64 e o fluxo no kind, com encerramento dos recursos. O job Compose continua verificando armazenamento binário e conflito; o smoke específico verifica a extração real.

Ao finalizar testes manuais, copie os resultados necessários e encerre os recursos que você iniciou. Para Compose, use `docker compose -f compose.yaml -f compose.local-storage.yaml down --volumes --remove-orphans`. Para o laboratório Kubernetes, remova os recursos do laboratório conforme o guia local. O comando de extração é uma execução única: aguarda os subprocessos e termina, sem criar consumidor ou serviço em segundo plano.


O chart 0.2.0 permite declarar ephemeral-storage e agendamento. No arquivo local, o worker pede 1 GiB de disco temporário e limita o total a 2 GiB, com scratch limitado a 1 GiB. NodeSelector e tolerations permanecem vazios. Esses recursos de disco se aplicam ao emptyDir em disco do Kubernetes; o tmpfs do overlay Compose consome memória.
