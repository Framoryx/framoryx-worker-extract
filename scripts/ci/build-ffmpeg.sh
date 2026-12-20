#!/usr/bin/env bash
set -euo pipefail

ffmpeg_version=9.1
ffmpeg_archive="ffmpeg-${ffmpeg_version}.tar.xz"
ffmpeg_sha256=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
ffmpeg_url="https://ffmpeg.org/releases/${ffmpeg_archive}"

base_directory="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
base_directory="${base_directory%/}"
prefix="${FFMPEG_PREFIX:-${1:-$base_directory/framoryx-ffmpeg-$ffmpeg_version}}"
cache_directory="${FFMPEG_CACHE_DIR:-$base_directory/framoryx-ffmpeg-cache}"
jobs="${FFMPEG_JOBS:-4}"
compiler="${CC:-cc}"

case "$prefix" in
  /*) ;;
  *)
    printf 'O destino do FFmpeg deve ser um caminho absoluto: %s\n' "$prefix" >&2
    exit 1
    ;;
esac
case "$jobs" in
  '' | *[!0-9]* | 0)
    printf 'FFMPEG_JOBS deve ser um inteiro positivo: %s\n' "$jobs" >&2
    exit 1
    ;;
esac

refuse_prefix() {
  printf 'Destino do FFmpeg recusado (%s): %s\n' "$1" "$prefix" >&2
  exit 1
}

prefix="${prefix%/}"
[[ -n "$prefix" ]] || refuse_prefix 'raiz do sistema'
[[ ! -L "$prefix" ]] || refuse_prefix 'link simbólico'
prefix_parent="${prefix%/*}"
[[ -n "$prefix_parent" ]] || prefix_parent=/
[[ -d "$prefix_parent" ]] || refuse_prefix 'diretório pai inexistente'
prefix="$(cd "$prefix_parent" && pwd -P)/${prefix##*/}"
prefix="${prefix//\/\//\/}"
script_directory="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
repository_root="$(git -C "$script_directory" rev-parse --show-toplevel 2>/dev/null || (cd "$script_directory/../.." && pwd -P))"
repository_root="$(cd "$repository_root" && pwd -P)"
for protected in / /tmp /private/tmp /var/tmp /private/var/tmp "${HOME:-}" "${TMPDIR:-}" "${RUNNER_TEMP:-}" "${RUNNER_TOOL_CACHE:-}" "${GITHUB_WORKSPACE:-}"; do
  protected="${protected%/}"
  [[ -n "$protected" ]] || continue
  if [[ -d "$protected" ]]; then
    protected="$(cd "$protected" && pwd -P)"
  fi
  [[ "$prefix" != "$protected" ]] || refuse_prefix 'diretório protegido'
done
case "$repository_root/" in
  "$prefix"/*) refuse_prefix 'contém o repositório' ;;
esac
case "$prefix/" in
  "$repository_root"/*) refuse_prefix 'dentro do repositório' ;;
esac

configure_options=(
  --prefix="$prefix"
  --cc="$compiler"
  --disable-autodetect
  --disable-everything
  --disable-network
  --disable-doc
  --disable-debug
  --disable-shared
  --enable-static
  --disable-programs
  --enable-ffmpeg
  --enable-ffprobe
  --disable-avdevice
  --disable-x86asm
  --enable-zlib
  --enable-protocol=file,pipe
  --enable-demuxer=mov,matroska,avi,image2,image_png_pipe,image_jpeg_pipe,concat,rawvideo
  --enable-muxer=mov,mp4,matroska,avi,image2,rawvideo,null
  --enable-decoder=h264,mpeg4,ffv1,rawvideo,png,mjpeg
  --enable-encoder=png,mjpeg,ffv1,mpeg4,rawvideo
  --enable-parser=h264,mpeg4video,png,mjpeg
  --enable-filter=select,setpts,scale,format,transpose,hflip,vflip,rotate,trim,testsrc,color,null,setsar
)

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    printf 'Nenhuma ferramenta de SHA-256 disponível (sha256sum ou shasum).\n' >&2
    return 1
  fi
}

configuration_stamp="$(printf '%s\n' "$ffmpeg_version" "$ffmpeg_sha256" "$compiler" "${configure_options[@]}")"
stamp_file="$prefix/.framoryx-build-stamp"
owner_file="$prefix/.framoryx-ffmpeg-owner"

prepare_prefix() {
  if [[ -e "$prefix" && ! -d "$prefix" ]]; then
    refuse_prefix 'não é diretório'
  fi
  if [[ -d "$prefix" ]]; then
    if [[ -f "$owner_file" || -f "$stamp_file" ]]; then
      rm -rf -- "$prefix"
    elif [[ -z "$(ls -A "$prefix")" ]]; then
      rmdir -- "$prefix"
    else
      refuse_prefix 'diretório existente sem marcador do build do FFmpeg'
    fi
  fi
  mkdir -- "$prefix"
  printf 'framoryx-ffmpeg %s\n' "$ffmpeg_version" > "$owner_file"
}

publish_paths() {
  if [[ -n "${GITHUB_ENV:-}" ]]; then
    printf 'FRAMORYX_TEST_FFMPEG=%s\n' "$prefix/bin/ffmpeg" >> "$GITHUB_ENV"
    printf 'FRAMORYX_TEST_FFPROBE=%s\n' "$prefix/bin/ffprobe" >> "$GITHUB_ENV"
  fi
  printf 'FRAMORYX_TEST_FFMPEG=%s\n' "$prefix/bin/ffmpeg"
  printf 'FRAMORYX_TEST_FFPROBE=%s\n' "$prefix/bin/ffprobe"
}

verify_installation() {
  local ffmpeg="$prefix/bin/ffmpeg"
  local ffprobe="$prefix/bin/ffprobe"
  [[ -x "$ffmpeg" && -x "$ffprobe" ]] || return 1
  local listing
  listing="$("$ffmpeg" -hide_banner -version)" || return 1
  [[ "$listing" == "ffmpeg version ${ffmpeg_version} "* ]] || return 1
  listing="$("$ffprobe" -hide_banner -version)" || return 1
  [[ "$listing" == "ffprobe version ${ffmpeg_version} "* ]] || return 1
  listing="$("$ffmpeg" -hide_banner -decoders)"
  for decoder in h264 mpeg4 ffv1 rawvideo png mjpeg; do
    grep -Eq "^ V[^ ]* ${decoder} " <<<"$listing" || { printf 'Decoder ausente no FFmpeg construído: %s\n' "$decoder" >&2; return 1; }
  done
  listing="$("$ffmpeg" -hide_banner -encoders)"
  for encoder in png mjpeg ffv1 mpeg4; do
    grep -Eq "^ V[^ ]* ${encoder} " <<<"$listing" || { printf 'Encoder ausente no FFmpeg construído: %s\n' "$encoder" >&2; return 1; }
  done
  listing="$("$ffmpeg" -hide_banner -protocols)"
  if grep -Eqx '[[:space:]]*(http|https|tcp|udp|rtmp|rtp|tls|crypto|data|subfile)' <<<"$listing"; then
    printf 'O FFmpeg construído expõe protocolos além de file e pipe.\n' >&2
    return 1
  fi
  return 0
}

if [[ -f "$stamp_file" ]] && [[ "$(cat "$stamp_file")" == "$configuration_stamp" ]] && verify_installation; then
  printf 'FFmpeg %s já construído em %s com a mesma configuração.\n' "$ffmpeg_version" "$prefix"
  publish_paths
  exit 0
fi

mkdir -p "$cache_directory"
archive_path="$cache_directory/$ffmpeg_archive"
if [[ ! -f "$archive_path" ]] || [[ "$(sha256_of "$archive_path")" != "$ffmpeg_sha256" ]]; then
  rm -f "$archive_path"
  curl --fail --silent --show-error --location --retry 3 --proto '=https' --tlsv1.2 \
    "$ffmpeg_url" --output "$archive_path.partial"
  mv "$archive_path.partial" "$archive_path"
fi
actual_sha256="$(sha256_of "$archive_path")"
if [[ "$actual_sha256" != "$ffmpeg_sha256" ]]; then
  printf 'Checksum do código-fonte do FFmpeg divergente: esperado %s, obtido %s.\n' "$ffmpeg_sha256" "$actual_sha256" >&2
  rm -f "$archive_path"
  exit 1
fi
printf 'Código-fonte do FFmpeg %s com checksum verificado.\n' "$ffmpeg_version"

build_directory="$(mktemp -d "$base_directory/framoryx-ffmpeg-build.XXXXXX")"
trap 'rm -rf "$build_directory"' EXIT
tar -xJf "$archive_path" -C "$build_directory"
source_directory="$build_directory/ffmpeg-$ffmpeg_version"

prepare_prefix
(
  cd "$source_directory"
  ./configure "${configure_options[@]}" >"$build_directory/configure.log" 2>&1 || {
    tail -n 40 "$build_directory/configure.log" >&2
    tail -n 40 ffbuild/config.log >&2 || true
    exit 1
  }
  make -j"$jobs" >"$build_directory/make.log" 2>&1 || {
    tail -n 60 "$build_directory/make.log" >&2
    exit 1
  }
  make install >"$build_directory/install.log" 2>&1 || {
    tail -n 40 "$build_directory/install.log" >&2
    exit 1
  }
)

if ! verify_installation; then
  printf 'O FFmpeg construído não atende aos componentes exigidos.\n' >&2
  exit 1
fi
printf '%s' "$configuration_stamp" > "$stamp_file"
printf 'FFmpeg %s construído em %s.\n' "$ffmpeg_version" "$prefix"
publish_paths
