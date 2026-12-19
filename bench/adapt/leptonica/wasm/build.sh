#!/usr/bin/env bash
# build.sh LEPTONICA_TARBALL WASI_SDK_TARBALL builds ../leptonica.wasm: the Leptonica 1.87.0 sources
# (https://github.com/DanBloomberg/leptonica/releases/download/1.87.0/leptonica-1.87.0.tar.gz, sha256
# c73363397f96eb1295602bf44d708a994ad42046c791bf03ea0505d829bdb6a7) without image codecs, with glue.c, compiled by
# wasi-sdk 34 (wasi-sdk-34.0-x86_64-linux.tar.gz, sha256 b761e3a0721dbae9c09a0059e5fdb2bf917d1b4a8a7b430fb3b5aafb0984b2c4).
set -euo pipefail
[[ $# -eq 2 ]] || { echo "usage: build.sh LEPTONICA_TARBALL WASI_SDK_TARBALL" >&2; exit 2; }
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/leptwasm.XXXXXX")"
trap 'rm -rf "$work"' EXIT

mkdir "$work/sdk" "$work/obj" "$work/gen"
tar -xzf "$2" -C "$work/sdk" --strip-components=1
sdk="$work/sdk"
tar -xzf "$1" -C "$work"
src="$work/leptonica-1.87.0/src"
# config_auto.h as configure writes it without any image library, fmemopen or fstatat.
printf '#define HAVE_LIBJPEG 0\n#define HAVE_LIBTIFF 0\n#define HAVE_LIBPNG 0\n#define HAVE_LIBZ 0\n#define HAVE_LIBGIF 0\n#define HAVE_LIBUNGIF 0\n#define HAVE_LIBWEBP 0\n#define HAVE_LIBWEBP_ANIM 0\n#define HAVE_LIBJP2K 0\n#define HAVE_FMEMOPEN 0\n#define HAVE_FSTATAT 0\n' >"$work/gen/config_auto.h"
# endianness.h as configure writes it for a little-endian target (wasm32 is).
sed -e 's/@APPLE_UNIVERSAL_BUILD@/0/' -e 's/@ENDIANNESS@/L_LITTLE_ENDIAN/' "$src/endianness.h.in" >"$work/gen/endianness.h"
# wasi-libc has no mkstemp, tmpfile or system; Leptonica's temporary files and external programs are not reached by
# the calls of glue.c, which defines them to fail.
echo 'int mkstemp(char *); int system(const char *);' >"$work/gen/shim.h"
flags=(--target=wasm32-wasip1 --sysroot="$sdk/share/wasi-sysroot" -O2 -msimd128 -DHAVE_CONFIG_H -include "$work/gen/shim.h" -I"$work/gen" -I"$src" -w
	-D_WASI_EMULATED_PROCESS_CLOCKS -ffile-prefix-map="$work"=leptwasm -ffile-prefix-map="$here"=leptwasm)
n=0
for f in "$src"/*.c "$here/glue.c"; do
	n=$((n + 1))
	echo "$sdk/bin/clang ${flags[*]} -c $f -o $work/obj/$(printf %04d $n).o"
done >"$work/commands"
xargs -P "${JOBS:-$(nproc)}" -I{} sh -c '{}' <"$work/commands"
"$sdk/bin/clang" "${flags[@]}" -mexec-model=reactor -Wl,--gc-sections -Wl,--export=lw_alloc -Wl,--export=lw_free \
	-Wl,--export=lw_deskew -Wl,--export=lw_shadow -Wl,--export=lw_median -lwasi-emulated-process-clocks "$work"/obj/*.o -o "$here/../leptonica.wasm"
