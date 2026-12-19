#!/usr/bin/env bash
# Builds Leptonica 1.87.0 (https://github.com/DanBloomberg/leptonica/releases/tag/1.87.0, the release asset's sha256
# below) as a static library without image codecs (the bench reads PNM, which Leptonica reads itself) and links
# scan_lept.c against it. Usage: build.sh <cache dir>; the program ends up in <cache dir>/scan_lept.
set -euo pipefail
cache=$1
here=$(cd "$(dirname "$0")" && pwd)
url=https://github.com/DanBloomberg/leptonica/releases/download/1.87.0/leptonica-1.87.0.tar.gz
sum=c73363397f96eb1295602bf44d708a994ad42046c791bf03ea0505d829bdb6a7
mkdir -p "$cache"
if [ ! -f "$cache/prefix/lib/libleptonica.a" ]; then
  work=$(mktemp -d "$cache/build.XXXXXX")
  trap 'rm -rf "$work"' EXIT
  curl -sSL -A Claude-Code -o "$work/src.tar.gz" "$url"
  echo "$sum  $work/src.tar.gz" | sha256sum -c --quiet
  tar xzf "$work/src.tar.gz" -C "$work"
  (cd "$work/leptonica-1.87.0" && ./configure --quiet --prefix="$cache/prefix" --disable-shared --disable-programs \
    --without-zlib --without-libpng --without-jpeg --without-giflib --without-libtiff --without-libwebp \
    --without-libwebpmux --without-libopenjpeg CFLAGS=-O2 >&2 && make -s -j4 >&2 && make -s install >&2)
fi
gcc -O2 -o "$cache/scan_lept" "$here/scan_lept.c" -I"$cache/prefix/include/leptonica" -L"$cache/prefix/lib" -lleptonica -lm
