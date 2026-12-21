SHELL := /bin/bash
.DEFAULT_GOAL := help
.NOTPARALLEL:

absolute_path = $(if $(filter /%,$(firstword $(1))),$(1),$(CURDIR)/$(1))

LAB_DIR ?= /tmp/framoryx-worker-lab
LAB_ROOT := $(call absolute_path,$(LAB_DIR))
MEDIA_DIR ?= ../framoryx-srv-media
MEDIA_ROOT := $(call absolute_path,$(MEDIA_DIR))
MEDIA_JAR ?= $(MEDIA_ROOT)/build/libs/framoryx-srv-media-0.0.1-SNAPSHOT.jar
MEDIA_ARTIFACT := $(call absolute_path,$(MEDIA_JAR))
WORKER_BIN ?= $(LAB_ROOT)/framoryx-worker-extract
WORKER_PATH := $(call absolute_path,$(WORKER_BIN))
FFMPEG_PREFIX ?= $(LAB_ROOT)/ffmpeg
FFMPEG_ROOT := $(call absolute_path,$(FFMPEG_PREFIX))
REPORT_DIR ?= $(LAB_ROOT)/reports
REPORT_ROOT := $(call absolute_path,$(REPORT_DIR))
IMAGE ?= framoryx-worker-extract:local
MEDIA_IMAGE ?= framoryx-srv-media:local

ifneq ($(strip $(JAVA_HOME)),)
export PATH := $(JAVA_HOME)/bin:$(PATH)
endif

export LAB_ROOT MEDIA_ROOT MEDIA_ARTIFACT WORKER_PATH FFMPEG_ROOT REPORT_ROOT IMAGE MEDIA_IMAGE
export PYTHONDONTWRITEBYTECODE := 1

.PHONY: help doctor doctor-docker doctor-kind build media-build ffmpeg image test vet local-test local-check broker-test kind-test kind-check kind-extraction-test media-image

help:
	@printf '%-18s %s\n' \
	  'make doctor' 'Confere ferramentas e Docker para a jornada coordenada local.' \
	  'make build' 'Compila o worker fora do repositório.' \
	  'make media-build' 'Gera o JAR no repositório indicado por MEDIA_DIR.' \
	  'make ffmpeg' 'Prepara FFmpeg/ffprobe 9.1 ou reutiliza a instalação indicada.' \
	  'make test' 'Executa a suíte Go com race e FFmpeg real.' \
	  'make vet' 'Executa a análise estática Go.' \
	  'make local-test' 'Prepara e testa a jornada coordenada; encerra os recursos próprios.' \
	  'make local-check' 'Testa a jornada com binário, JAR e FFmpeg já preparados.' \
	  'make broker-test' 'Testa ACK, redelivery e quarentena; remove o broker de teste.' \
	  'make image' 'Constrói e carrega a imagem no daemon Docker atual.' \
	  'make media-image' 'Compila o serviço de mídia e constrói sua imagem.' \
	  'make kind-test' 'Prepara imagens e testa o fluxo coordenado completo no kind.' \
	  'make kind-check' 'Testa o fluxo no kind com as imagens já preparadas.' \
	  'make kind-extraction-test' 'Testa extração manual no kind e remove o cluster criado.'
	@printf '\n%s\n' 'Exemplo: make local-test MEDIA_DIR=/caminho/framoryx-srv-media' \
	  'Variáveis: JAVA_HOME, LAB_DIR, MEDIA_DIR, MEDIA_JAR, WORKER_BIN, FFMPEG_PREFIX, REPORT_DIR, IMAGE, MEDIA_IMAGE.'

doctor-docker:
	@command -v docker >/dev/null || { printf 'Docker não encontrado.\n' >&2; exit 1; }
	@docker info >/dev/null

doctor: doctor-docker
	@set -e; for tool in go python3 java keytool openssl; do \
	  command -v "$$tool" >/dev/null || { printf 'Ferramenta ausente: %s\n' "$$tool" >&2; exit 1; }; \
	done
	@java -version 2>&1 | grep -E 'version "25[."]' >/dev/null || { printf 'Configure Java 25 no PATH ou em JAVA_HOME.\n' >&2; exit 1; }
	@printf 'Ferramentas da jornada coordenada disponíveis. O Docker não foi iniciado por este comando.\n'

doctor-kind: doctor-docker
	@set -e; for tool in kind kubectl python3 keytool openssl; do \
	  command -v "$$tool" >/dev/null || { printf 'Ferramenta ausente: %s\n' "$$tool" >&2; exit 1; }; \
	done
	@docker buildx version

build:
	@mkdir -p "$${LAB_ROOT}"
	go build -trimpath -o "$${WORKER_PATH}" ./cmd

media-build:
	@test -x "$${MEDIA_ROOT}/gradlew" || { printf 'Gradle Wrapper ausente em MEDIA_DIR. Informe o repositório de mídia.\n' >&2; exit 1; }
	cd "$${MEDIA_ROOT}" && ./gradlew --no-daemon -Pkotlin.compiler.execution.strategy=in-process bootJar

ffmpeg:
	@mkdir -p "$${LAB_ROOT}"
	@if [[ ! -x "$${FFMPEG_ROOT}/bin/ffmpeg" || ! -x "$${FFMPEG_ROOT}/bin/ffprobe" ]]; then \
	  FFMPEG_PREFIX="$${FFMPEG_ROOT}" bash scripts/ci/build-ffmpeg.sh; \
	fi
	@set -euo pipefail; for tool in ffmpeg ffprobe; do \
	  "$${FFMPEG_ROOT}/bin/$$tool" -version | grep -E "^$$tool version 9[.]1([[:space:]]|$$)" >/dev/null || \
	    { printf 'O laboratório exige %s 9.1.\n' "$$tool" >&2; exit 1; }; \
	done

test: ffmpeg
	FRAMORYX_TEST_FFMPEG="$${FFMPEG_ROOT}/bin/ffmpeg" \
	FRAMORYX_TEST_FFPROBE="$${FFMPEG_ROOT}/bin/ffprobe" \
	FRAMORYX_TEST_FFMPEG_REQUIRED=1 go test -count=1 -race -shuffle=on ./...

vet:
	go vet ./...

local-test: doctor build media-build ffmpeg local-check

local-check: doctor
	python3 scripts/ci/check-coordinated-flow.py \
	  --media-jar "$${MEDIA_ARTIFACT}" --worker "$${WORKER_PATH}" \
	  --ffmpeg "$${FFMPEG_ROOT}/bin/ffmpeg" --ffprobe "$${FFMPEG_ROOT}/bin/ffprobe" \
	  --report-dir "$${REPORT_ROOT}"

broker-test: doctor-docker
	bash scripts/ci/check-broker.sh

image: doctor-docker
	docker buildx build --load -t "$${IMAGE}" .

media-image: doctor-docker media-build
	@case "$${MEDIA_ARTIFACT}" in "$${MEDIA_ROOT}/"*) ;; *) printf 'MEDIA_JAR precisa estar dentro de MEDIA_DIR para a imagem.\n' >&2; exit 1;; esac
	docker buildx build --load -t "$${MEDIA_IMAGE}" --build-arg "JAR_FILE=$${MEDIA_ARTIFACT#$${MEDIA_ROOT}/}" "$${MEDIA_ROOT}"

kind-test: doctor-kind image media-image kind-check

kind-check: doctor-kind
	python3 scripts/ci/check-kind-coordinated.py --worker-image "$${IMAGE}" \
	  --media-image "$${MEDIA_IMAGE}" --report-dir "$${REPORT_ROOT}/kind-coordinated"

kind-extraction-test: doctor-kind image
	KIND_REPORT_DIR="$${REPORT_ROOT}/kind" bash scripts/ci/check-kind-extraction.sh "$${IMAGE}"
