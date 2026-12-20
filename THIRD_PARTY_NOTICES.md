# Componentes de terceiros na imagem de execução

Este arquivo identifica os componentes de terceiros incluídos na imagem do worker e onde estão suas licenças e seus códigos-fonte. É informativo e não constitui orientação jurídica. As licenças originais prevalecem sobre este resumo.

O binário `framoryx-worker-extract` é compilado separadamente em Go, com `CGO_ENABLED=0`, e não é ligado às bibliotecas do FFmpeg. O worker executa `ffmpeg` e `ffprobe` como processos externos. As dependências Go estão declaradas em `go.mod` e `go.sum`, cada uma com sua própria licença.

## Imagem base

- Alpine Linux 3.25.1, imagem oficial `alpine:3.25.1`, fixada pelo índice multiarquitetura `sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e`.
- Projeto e licenças dos pacotes: <https://alpinelinux.org/> e <https://gitlab.alpinelinux.org/alpine/aports>.
- Os metadados de cada pacote instalado, inclusive a licença declarada, ficam na própria imagem em `/lib/apk/db/installed`.

## FFmpeg

- Pacote Alpine `ffmpeg=9.1-r0`, repositório `v3.25/community`, arquiteturas `x86_64` e `aarch64`. As bibliotecas `ffmpeg-libs` e demais dependências são instaladas pelo `apk` a partir do mesmo repositório.
- Licença declarada pelo pacote: `GPL-2.0-or-later AND LGPL-2.1-or-later`. A receita do pacote habilita, entre outras opções, `--enable-gpl` e `--enable-version3`. As consequências dessas opções estão descritas pelo projeto FFmpeg em <https://ffmpeg.org/legal.html> e no arquivo `LICENSE.md` da distribuição de código-fonte.
- Receita de build (APKBUILD), com opções de configuração, patches e checksums: <https://gitlab.alpinelinux.org/alpine/aports/-/blob/3.25-stable/community/ffmpeg/APKBUILD>.
- Código-fonte original indicado pela receita: <https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz>, com assinatura em <https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz.asc>.
- Os pacotes binários e de código-fonte correspondentes são distribuídos pelos espelhos do Alpine Linux (<https://dl-cdn.alpinelinux.org/alpine/v3.25/>).

## Componentes dos testes de CI

O FFmpeg compilado por `scripts/ci/build-ffmpeg.sh`, usado somente nos testes de CI, não é incluído na imagem. O script documenta a versão, o checksum e os componentes habilitados.
