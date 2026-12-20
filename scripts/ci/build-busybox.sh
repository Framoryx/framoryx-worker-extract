#!/bin/sh
set -eu

alpine_version=3.25.1
aports_commit=4d62dac8d4f41291a4424ce7bc29773a53d72336
archive_sha256=572bb92388ec98d05f7e61a9667bf50a1f5c9ea7fe01e36472a1d9df0a064b26
apkbuild_sha256=2e0465297d357519f43ce1ee3466eb9c94a96ae7a0c082c457ab8d3c35490e41
package_version=1.38.0-r13
packages="busybox busybox-binsh ssl_client"
archive_url="https://gitlab.alpinelinux.org/api/v4/projects/alpine%2Faports/repository/archive.tar.gz?sha=${aports_commit}&path=main/busybox"
builder=builder
builder_home=/home/builder
key_directory="$builder_home/.config/abuild"

fail() {
  printf '%s\n' "$1" >&2
  exit 1
}

output="${1:-}"
case "$output" in
  /*) ;;
  *) fail "Informe um diretório de saída absoluto." ;;
esac
[ "$(id -u)" = 0 ] || fail "A preparação do build do BusyBox exige root no estágio de build."
[ ! -e "$output" ] || fail "O diretório de saída já existe: $output"
. /etc/os-release
[ "${ID:-}" = alpine ] && [ "${VERSION_ID:-}" = "$alpine_version" ] || fail "O build exige Alpine $alpine_version."

apk add --no-cache alpine-sdk curl tzdata

addgroup -S abuild 2>/dev/null || true
adduser -D -s /bin/sh "$builder"
addgroup "$builder" abuild

download_directory="$(mktemp -d)"
curl --fail --silent --show-error --location --retry 3 --proto '=https' --tlsv1.2 \
  "$archive_url" --output "$download_directory/aports.tar.gz"
printf '%s  %s\n' "$archive_sha256" "$download_directory/aports.tar.gz" | sha256sum -c -

recipe_root="$builder_home/aports"
mkdir -p "$recipe_root"
tar -xzf "$download_directory/aports.tar.gz" -C "$recipe_root" --strip-components=1
rm -rf "$download_directory"
recipe="$recipe_root/main/busybox"
printf '%s  %s\n' "$apkbuild_sha256" "$recipe/APKBUILD" | sha256sum -c -
grep -qx 'pkgver=1.38.0' "$recipe/APKBUILD" || fail "Versão inesperada na receita."
grep -qx 'pkgrel=13' "$recipe/APKBUILD" || fail "Revisão inesperada na receita."
chown -R "$builder:$builder" "$builder_home"

su -l "$builder" -c 'abuild-keygen -a -n'
public_keys="$(find "$key_directory" -maxdepth 1 -type f -name '*.rsa.pub')"
[ "$(printf '%s\n' "$public_keys" | grep -c .)" = 1 ] || fail "Esperada exatamente uma chave pública efêmera."
install -m 0644 "$public_keys" /etc/apk/keys/

repository="$builder_home/packages"
su -l "$builder" -c "cd '$recipe' && abuild -r -P '$repository'"
mkdir -p "$output/packages" "$output/keys"
for package in $packages; do
  file="$(find "$repository" -type f -name "$package-$package_version.apk")"
  [ "$(printf '%s\n' "$file" | grep -c .)" = 1 ] || fail "Pacote ausente ou duplicado: $package-$package_version.apk"
  [ -s "$file" ] || fail "Pacote não gerado: $package-$package_version.apk"
  apk verify "$file"
  install -m 0444 "$file" "$output/packages/"
done
install -m 0444 "$public_keys" "$output/keys/"

find "$key_directory" -maxdepth 1 -type f -name '*.rsa' -exec rm -f {} +
if grep -rqs 'PRIVATE KEY' "$output"; then
  fail "Material de chave privada encontrado na saída."
fi
[ "$(find "$output" -type f | wc -l)" = 4 ] || fail "A saída deve conter três pacotes e uma chave pública."
printf 'BusyBox %s compilado da receita aports %s e assinado com chave efêmera.\n' "$package_version" "$aports_commit"
