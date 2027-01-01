#!/bin/sh
set -eu

version=v0.1.0
url="https://github.com/version-1/amida/releases/download/$version"
bin_dir="${HOME:?HOME is required}/.local/bin"

platform="$(uname -s)-$(uname -m)"
case "$platform" in
  Darwin-arm64) target=darwin-arm64 ;;
  Darwin-x86_64) target=darwin-amd64 ;;
  Linux-aarch64|Linux-arm64) target=linux-arm64 ;;
  Linux-x86_64) target=linux-amd64 ;;
  *) echo "Unsupported platform: $platform" >&2; exit 1 ;;
esac

archive="amida-$version-$target.tar.gz"
if [ -d "$bin_dir/amida" ]; then
  echo "$bin_dir/amida is a directory" >&2
  exit 1
fi
mkdir -p "$bin_dir"
tmp=$(mktemp -d "$bin_dir/.amida.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

cd "$tmp"
curl -fsSL "$url/$archive" -o "$archive"
curl -fsSL "$url/SHA256SUMS" -o SHA256SUMS
awk -v file="$archive" '$2 == file { print $1 "  " file }' SHA256SUMS > checksum
if [ ! -s checksum ]; then
  echo "Missing checksum for $archive" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum -c checksum
else
  shasum -a 256 -c checksum
fi

tar -xzf "$archive" amida
chmod 755 amida
mv -f amida "$bin_dir/amida"
echo "Installed Amida $version at $bin_dir/amida"
