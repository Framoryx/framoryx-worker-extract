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

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS runtime

RUN apk add --no-cache ffmpeg=9.1-r0 \
    && test -s /etc/ssl/certs/ca-certificates.crt \
    && /usr/bin/ffmpeg -hide_banner -version \
    && /usr/bin/ffprobe -hide_banner -version

COPY --chmod=0444 THIRD_PARTY_NOTICES.md /usr/share/doc/framoryx-worker-extract/THIRD_PARTY_NOTICES.md
COPY --from=build --chmod=0555 /out/framoryx-worker-extract /usr/local/bin/framoryx-worker-extract

USER 65532:65532
WORKDIR /
ENTRYPOINT ["/usr/local/bin/framoryx-worker-extract"]
