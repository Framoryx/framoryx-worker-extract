# Processamento real de vídeo

O adapter de FFmpeg implementa `ArchiveProcessor`, preservando o domínio e a porta existentes. O comando `local-extract` já aciona o processador no perfil local; a imagem final inclui FFmpeg e ffprobe pelo pacote Alpine fixado. O comando manual não atualiza o serviço de mídia; o consumidor supervisionado também usa esse adapter na jornada Spring/RabbitMQ, com storage local. S3 permanece pendente.

## Contrato

O construtor recebe caminhos de `ffmpeg` e `ffprobe`, workspace absoluto existente e gravável, além de limites operacionais positivos de bytes de origem e quantidade de frames, menores que o máximo de int64 para reservar a sentinela de detecção de excesso. Esses limites são explícitos por execução e não representam limites de produto. Não há instalação automática de executáveis nem resolução por URL.

A origem é copiada para arquivo privado e seekable. `ffprobe` decodifica a primeira trilha de vídeo para obter os timestamps e durações dos frames; a duração declarada no cabeçalho, sozinha, não autoriza um trecho. Timestamps ausentes, regressivos ou sem duração utilizável são rejeitados nesta versão. Isso inclui AVI de taxa variável quando não fornece durações por frame. O fim observado depende da duração efetivamente reportada no último frame, e pode diferir da duração nominal de uma fixture ou do container. Os containers permitidos são MOV/MP4, Matroska/WebM e AVI, com protocolo de leitura local. Playlists e protocolos de rede não são aceitos. Codecs disponíveis dependem do build fixado de FFmpeg; não há suporte universal anunciado.

## Seleção de imagens

- Tempos relativos ao primeiro frame apresentado, começando em zero.
- Trechos `[Start, End)`: início incluído, fim excluído, em ordem cronológica e sem sobreposição; trechos adjacentes são válidos.
- `all_frames`: preserva os frames decodificados dentro de cada trecho, sem conversão para cadência constante.
- `sampling`: a grade reinicia em `Start` de cada trecho, nos instantes `Start + n * FrameInterval`. Seleciona o primeiro frame em/após o instante; um frame não é repetido para atender vários instantes.
- Cada trecho deve conter ao menos um frame e seu fim deve caber no fim observado do vídeo. Trecho sem frames ou além do fim falha; não há truncamento silencioso.
- A rotação de apresentação indicada pelo arquivo é respeitada pelo FFmpeg. Não há redimensionamento ou desentrelaçamento adicional. Casos de pixel aspect ratio e formatos não cobertos devem ser avaliados antes de anunciar suporte.
- PNG e JPEG são os formatos de imagem existentes no domínio. Um ZIP reúne todos os trechos, com entradas relativas e únicas `segment-0001/frame-000001.png` ou `.jpeg`, em ordem de segmento e frame.

A seleção usa PTS inteiros normalizados e a timebase racional da trilha. Os limites de trecho são convertidos para ticks por divisão inteira com arredondamento para cima; os coeficientes de sampling são reduzidos antes de avaliar a grade, evitando perda de frames em intervalos como 100 ms. Grades de sampling que excedam a faixa numérica exata usada pelo filtro são rejeitadas com erro de limite operacional, sem acrescentar tolerância temporal ou alterar a seleção. Os testes verificam fronteiras e vídeos de taxa variável; não assumir que duração multiplicada por FPS corresponde à quantidade de frames.

## Ciclo de vida e falhas

A origem continua pertencendo ao chamador. Em sucesso, `Body.Close()` fecha o ZIP e remove o workspace; o chamador deve fechá-lo inclusive se o armazenamento falhar. Em qualquer falha do adapter, `Body` é nulo e a limpeza é tentada antes do retorno. Erros de limpeza são preservados.

`ProcessingDuration` inclui cópia, inspeção, extração e montagem do ZIP; exclui o armazenamento pelo chamador. Não é uma medida exclusiva do subprocesso.

Cancelamento encerra e aguarda o subprocesso. Leituras de origem verificam contexto entre chamadas: um `Read` externo intrinsecamente bloqueado depende do transporte para ser interrompido. Diagnósticos brutos do FFmpeg não são incorporados aos logs ou erros públicos, evitando exposição de caminhos ou conteúdo da mídia.

Limites de frames são aplicados com parada antecipada da saída e verificação antes da montagem do ZIP. Limites de disco/memória/CPU/tempo do ambiente continuam necessários: origem, imagens e ZIP podem coexistir. Os valores atuais de scratch não prometem suporte a qualquer vídeo. O adapter não publica arquivo no storage quando o processamento falha.

Um mesmo resultado não tem promessa de igualdade byte a byte entre builds, encoders ou arquiteturas. O armazenamento local mantém sua regra de conflito; a execução por comando deve receber destino exclusivo, sem sobrescrever dados existentes.

## Validação e disponibilidade

O job específico de processamento deve exigir ferramentas reais, com versão e checksum fixados; sua ausência causa falha. A suíte comum também testa configuração e falhas sem depender de FFmpeg instalado globalmente. A CI já executa extração real na imagem em amd64/arm64 e no kind; a jornada coordenada completa usa as mesmas ferramentas, com a contraparte Spring e RabbitMQ reais.

Referências: [FFmpeg](https://ffmpeg.org/ffmpeg.html), [filtros](https://ffmpeg.org/ffmpeg-filters.html) e [ffprobe](https://ffmpeg.org/ffprobe.html).


### Executar os testes reais

Em um ambiente com compilador C, make, curl, tar/xz e zlib de desenvolvimento:

```sh
FFMPEG_PREFIX=/tmp/framoryx-ffmpeg bash scripts/ci/build-ffmpeg.sh
FRAMORYX_TEST_FFMPEG=/tmp/framoryx-ffmpeg/bin/ffmpeg \
FRAMORYX_TEST_FFPROBE=/tmp/framoryx-ffmpeg/bin/ffprobe \
bash scripts/ci/test-ffmpeg.sh
```

O script compila ferramentas isoladas, sem instalar globalmente. A versão, o checksum e os componentes habilitados estão fixados no script. Para cobertura da suíte completa, disponibilize as mesmas duas variáveis e execute `go test -race -coverpkg=./internal/... -coverprofile=coverage.out ./...`, seguido de `go vet ./...` e `bash scripts/ci/check-coverage.sh coverage.out`.

### Quando testar no Kubernetes

1. Adapter e testes reais: disponíveis com seleção temporal e erros definidos acima.
2. Comando local: disponível como `local-extract` no host, com importação → processamento → armazenamento → recuperação do ZIP usando o perfil local, sem alterar status no serviço Spring. Veja o [guia de execução](local-storage.md#extração-manual-no-host).
3. Imagem com FFmpeg e prova read-only/nonroot: o smoke em container e o laboratório kind estão na CI. Veja os comandos no [guia Kubernetes](kubernetes-local.md), incluindo encerramento automático e extração de vídeo próprio no pod.

A jornada técnica Spring → RabbitMQ → worker → desfecho/ZIP está disponível por `make kind-test MEDIA_DIR=/caminho/framoryx-srv-media`, incluindo duplicata, quarentena, recuperação após lease expirado e esgotamento de tentativas. Ela prepara fixtures internas; API pública de solicitação/download e armazenamento S3 continuam pendentes. A prova manual e a prova coordenada têm escopos distintos.

A equivalência entre PTS/timebase da trilha inspecionada e do filtro de extração é uma premissa validada pelas fixtures dos containers testados; formatos e builds adicionais exigem nova prova. O processamento atual faz uma inspeção leve, uma varredura completa e uma extração por trecho; otimizações de seek ficam para medição posterior.
