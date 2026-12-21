#!/usr/bin/env bash
set -euo pipefail

ffmpeg_path="${FRAMORYX_TEST_FFMPEG:-}"
ffprobe_path="${FRAMORYX_TEST_FFPROBE:-}"

for variable in FRAMORYX_TEST_FFMPEG FRAMORYX_TEST_FFPROBE; do
  value="${!variable:-}"
  if [[ -z "$value" ]]; then
    printf '%s é obrigatório para os testes com FFmpeg real.\n' "$variable" >&2
    exit 1
  fi
  case "$value" in
    /*) ;;
    *)
      printf '%s deve ser um caminho absoluto: %s\n' "$variable" "$value" >&2
      exit 1
      ;;
  esac
  if [[ ! -f "$value" || ! -x "$value" ]]; then
    printf '%s não aponta para um executável: %s\n' "$variable" "$value" >&2
    exit 1
  fi
done

for executable in "$ffmpeg_path" "$ffprobe_path"; do
  version_output="$("$executable" -hide_banner -version)"
  printf '%s\n' "${version_output%%$'\n'*}"
done

export FRAMORYX_TEST_FFMPEG="$ffmpeg_path"
export FRAMORYX_TEST_FFPROBE="$ffprobe_path"
export FRAMORYX_TEST_FFMPEG_REQUIRED=1

go test -count=1 -race -shuffle=on "$@" ./tests/adapters/ffmpeg/...
