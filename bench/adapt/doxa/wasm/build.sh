#!/usr/bin/env bash
# build.sh DOXA_TARBALL WASI_SDK_TARBALL builds ../doxa.wasm: the header-only doxa library at its tag v0.9.9-doxapy
# (https://github.com/brandonmpetty/Doxa/archive/refs/tags/v0.9.9-doxapy.tar.gz, sha256
# b70b1d6636ba6393268b2770c847aae66c4fa096f8bb80e63c55d936b0960174) with glue.cpp, compiled by wasi-sdk 34
# (wasi-sdk-34.0-x86_64-linux.tar.gz, sha256 b761e3a0721dbae9c09a0059e5fdb2bf917d1b4a8a7b430fb3b5aafb0984b2c4), with
# WebAssembly SIMD128, which doxa's SIMD.h uses, and without C++ exceptions, which its binarisation never throws.
set -euo pipefail
[[ $# -eq 2 ]] || { echo "usage: build.sh DOXA_TARBALL WASI_SDK_TARBALL" >&2; exit 2; }
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/doxawasm.XXXXXX")"
trap 'rm -rf "$work"' EXIT
mkdir "$work/sdk"
tar -xzf "$2" -C "$work/sdk" --strip-components=1
sdk="$work/sdk"
tar -xzf "$1" -C "$work"
"$sdk/bin/clang++" --target=wasm32-wasip1 --sysroot="$sdk/share/wasi-sysroot" -O2 -msimd128 -std=c++20 -fno-exceptions \
	-I"$work/Doxa-0.9.9-doxapy/Doxa" -mexec-model=reactor -Wl,--export=dx_alloc -Wl,--export=dx_free \
	-Wl,--export=dx_binarize -ffile-prefix-map="$work"=doxawasm -ffile-prefix-map="$here"=doxawasm \
	"$here/glue.cpp" -o "$here/../doxa.wasm"
