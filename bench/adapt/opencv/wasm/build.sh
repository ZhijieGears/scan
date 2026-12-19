#!/usr/bin/env bash
# build.sh OPENCV_TARBALL WASI_SDK_TARBALL builds ../opencv.wasm: OpenCV 5.1.0's core, imgproc and geometry
# (https://github.com/opencv/opencv/archive/refs/tags/5.1.0.tar.gz, sha256
# 638c1dae7e37e45afea21aa217dc667ad7cf57acc66cdf652c074f1e0e5ad6d2) with glue.cpp, compiled by wasi-sdk 34
# (wasi-sdk-34.0-x86_64-linux.tar.gz, sha256 b761e3a0721dbae9c09a0059e5fdb2bf917d1b4a8a7b430fb3b5aafb0984b2c4) and
# configured by cmake 4.2.1 (uv tool run --from cmake==4.2.1). OpenCV has no WASI build of its own: threads,
# HarfBuzz and the optional libraries are off; its WebAssembly SIMD128 code (intrin_wasm.hpp) is turned on by hand,
# as only Emscripten turns it on (cv_cpu_dispatch.h), with an emscripten/version.h that names a version new enough
# for its current intrinsic names; C++ exceptions use the exnref form wazero v1.12 runs.
set -euo pipefail
[[ $# -eq 2 ]] || { echo "usage: build.sh OPENCV_TARBALL WASI_SDK_TARBALL" >&2; exit 2; }
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d "${TMPDIR:-/tmp}/opencvwasm.XXXXXX")"
trap 'rm -rf "$work"' EXIT
mkdir "$work/sdk" "$work/shim" "$work/shim/emscripten"
tar -xzf "$2" -C "$work/sdk" --strip-components=1
sdk="$work/sdk"
tar -xzf "$1" -C "$work"
src="$work/opencv-5.1.0"
printf '#define __EMSCRIPTEN_major__ 4\n#define __EMSCRIPTEN_minor__ 0\n#define __EMSCRIPTEN_tiny__ 0\n' >"$work/shim/emscripten/version.h"
fl="-msimd128 -DCV_WASM_SIMD=1 -include wasm_simd128.h -I$work/shim -fwasm-exceptions -mllvm -wasm-use-legacy-eh=false -D_WASI_EMULATED_PROCESS_CLOCKS -D_WASI_EMULATED_SIGNAL -D_WASI_EMULATED_MMAN -ffile-prefix-map=$work=opencvwasm"
uv tool run --from cmake==4.2.1 cmake -S "$src" -B "$work/build" -G "Unix Makefiles" \
	-DCMAKE_TOOLCHAIN_FILE="$sdk/share/cmake/wasi-sdk-p1.cmake" -DWASI_SDK_PREFIX="$sdk" \
	-DCMAKE_BUILD_TYPE=Release -DBUILD_LIST=core,imgproc -DBUILD_SHARED_LIBS=OFF \
	-DCMAKE_C_FLAGS="$fl" -DCMAKE_CXX_FLAGS="$fl" \
	-DOPENCV_DISABLE_THREAD_SUPPORT=ON -DWITH_PTHREADS_PF=OFF -DWITH_IPP=OFF -DWITH_ITT=OFF -DWITH_OPENCL=OFF \
	-DWITH_EIGEN=OFF -DWITH_LAPACK=OFF -DWITH_OPENMP=OFF -DWITH_TBB=OFF -DWITH_ADE=OFF -DWITH_PROTOBUF=OFF \
	-DBUILD_ZLIB=ON -DBUILD_TESTS=OFF -DBUILD_PERF_TESTS=OFF -DBUILD_EXAMPLES=OFF -DBUILD_opencv_apps=OFF \
	-DCV_ENABLE_INTRINSICS=ON -DCPU_BASELINE= -DCPU_DISPATCH= -DOPENCV_GENERATE_PKGCONFIG=OFF -DCV_TRACE=OFF \
	-DWITH_VA=OFF -DWITH_VA_INTEL=OFF -DBUILD_JAVA=OFF -DBUILD_opencv_python3=OFF -DWITH_FFMPEG=OFF -DWITH_GTK=OFF \
	-DWITH_HARFBUZZ=OFF -DBUILD_HARFBUZZ=OFF >&2
make -C "$work/build" -j"${JOBS:-$(nproc)}" opencv_imgproc opencv_geometry >&2
b="$work/build"
# shellcheck disable=SC2086 # fl holds several flags
"$sdk/bin/clang++" --target=wasm32-wasip1 --sysroot="$sdk/share/wasi-sysroot" -O2 $fl -std=c++17 -I"$b" \
	-I"$src/include" -I"$src/modules/core/include" -I"$src/modules/imgproc/include" -I"$src/modules/geometry/include" \
	-ffile-prefix-map="$here"=opencvwasm -mexec-model=reactor -L"$sdk/share/wasi-sysroot/lib/wasm32-wasip1/eh" \
	"$here/glue.cpp" "$b/lib/libopencv_geometry.a" "$b/lib/libopencv_imgproc.a" "$b/lib/libopencv_core.a" \
	"$b/3rdparty/lib/libzlib.a" -lunwind -lwasi-emulated-process-clocks -lwasi-emulated-signal -lwasi-emulated-mman \
	-Wl,--export=cv_alloc -Wl,--export=cv_free -Wl,--export=cv_warp -Wl,--export=cv_median -Wl,--export=cv_enhance \
	-Wl,--export=cv_shadow -o "$here/../opencv.wasm"
