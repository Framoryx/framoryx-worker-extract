FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build

WORKDIR /src
ENV GOTOOLCHAIN=local

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd ./cmd
COPY internal ./internal

ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/framoryx-worker-extract ./cmd

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS busybox-build

COPY --chmod=0555 scripts/ci/build-busybox.sh /usr/local/bin/build-busybox
RUN /usr/local/bin/build-busybox /out

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS runtime

COPY --from=busybox-build /out/keys/ /etc/apk/keys/
RUN --mount=type=bind,from=busybox-build,source=/out/packages,target=/tmp/framoryx-apks \
    apk add --no-cache \
        /tmp/framoryx-apks/busybox-1.38.0-r13.apk \
        /tmp/framoryx-apks/busybox-binsh-1.38.0-r13.apk \
        /tmp/framoryx-apks/ssl_client-1.38.0-r13.apk \
        ffmpeg=9.1-r0 \
    && for package in busybox busybox-binsh ssl_client; do \
        apk list --installed "$package" | grep -q "^$package-1.38.0-r13 " || exit 1; \
    done \
    && apk list --installed ffmpeg | grep -q '^ffmpeg-9.1-r0 ' \
    && ! grep -rqs 'PRIVATE KEY' /etc/apk/keys \
    && test -s /etc/ssl/certs/ca-certificates.crt \
    && /usr/bin/ffmpeg -hide_banner -version \
    && /usr/bin/ffprobe -hide_banner -version

COPY --chmod=0444 THIRD_PARTY_NOTICES.md /usr/share/doc/framoryx-worker-extract/THIRD_PARTY_NOTICES.md
COPY --from=build --chmod=0555 /out/framoryx-worker-extract /usr/local/bin/framoryx-worker-extract

USER 65532:65532
WORKDIR /
ENTRYPOINT ["/usr/local/bin/framoryx-worker-extract"]
