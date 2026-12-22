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

## BusyBox compilado neste build

Os pacotes `busybox`, `busybox-binsh` e `ssl_client` da imagem, versão `1.38.0-r13`, não vêm dos espelhos do Alpine. Eles são compilados durante o build da imagem, na mesma arquitetura de destino, a partir da receita oficial do Alpine, sem alterações na receita, nos patches ou na revisão do pacote. Os demais pacotes vêm do repositório estável `v3.25`.

- Motivo: na adoção dessa receita, os índices estáveis `v3.25` não ofereciam o pacote corrigido para todas as arquiteturas usadas.
- Receita: aports, commit `4d62dac8d4f41291a4424ce7bc29773a53d72336`, diretório `main/busybox` (<https://gitlab.alpinelinux.org/alpine/aports/-/tree/4d62dac8d4f41291a4424ce7bc29773a53d72336/main/busybox>).
- Arquivo da receita obtido em <https://gitlab.alpinelinux.org/api/v4/projects/alpine%2Faports/repository/archive.tar.gz?sha=4d62dac8d4f41291a4424ce7bc29773a53d72336&path=main/busybox>, com SHA-256 `572bb92388ec98d05f7e61a9667bf50a1f5c9ea7fe01e36472a1d9df0a064b26`; o `APKBUILD` extraído tem SHA-256 `2e0465297d357519f43ce1ee3466eb9c94a96ae7a0c082c457ab8d3c35490e41`.
- Código-fonte original: <https://busybox.net/downloads/busybox-1.38.0.tar.bz2>. O `abuild` confere esse arquivo e todos os patches pelos SHA-512 declarados no `APKBUILD` e executa a suíte de testes da própria receita.
- Licença declarada pela receita: `GPL-2.0-only`. O código-fonte correspondente é o arquivo original acima com os patches e arquivos do diretório da receita no commit indicado.
- Assinatura: os pacotes são assinados por uma chave gerada para cada build e descartada ao final. A chave pública fica em `/etc/apk/keys/`. Essa assinatura identifica apenas este build; ela não é uma assinatura do projeto Alpine Linux.
- Reprodução: `scripts/ci/build-busybox.sh`, executado no estágio `busybox-build` do `Dockerfile`, sobre a mesma imagem base fixada por digest.

## Limite conhecido da validação upstream

Na [validação da entrega da imagem](https://github.com/Framoryx/framoryx-worker-extract/pull/24), a receita upstream registrou `FAIL: date-timezone` na primeira chamada de `make`, sem propagar essa falha no resultado final de `check()`. A receita e seus testes não foram alterados para ocultar o diagnóstico. Portanto, build concluído não significa aprovação integral da suíte upstream do BusyBox. Os scans HIGH/CRITICAL e as provas reais de extração amd64/arm64 e kind são evidências separadas do projeto.

Acompanhar a disponibilidade dos APKs oficiais corrigidos nas duas arquiteturas permite avaliar a simplificação futura do build, sem remover os scans ou presumir equivalência dos testes upstream.

## Componentes dos testes de CI

O FFmpeg compilado por `scripts/ci/build-ffmpeg.sh`, usado somente nos testes de CI, não é incluído na imagem. O script documenta a versão, o checksum e os componentes habilitados.
