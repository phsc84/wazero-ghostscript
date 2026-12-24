#!/usr/bin/env bash
# Builds ghostscript.wasm: Ghostscript (upstream/ghostpdl + patches/) compiled
# with wasi-sdk to a WASI preview 1 command module, stripped down to the
# devices DeskSafe needs (pdfwrite for PDF/A, ppmraw for previews; bbox and
# nullpage come with them).
#
# setjmp/longjmp, which Ghostscript uses for error handling, is compiled to
# WebAssembly exception handling in its current form (try_table/exnref).
# The runtime must support that (wazero >= v1.12.0, see SPEC-thirdparty TP-8a).
#
# Usage:  build/build.sh            (needs WASI_SDK, gcc, autoconf, make, git, patch)
#         build/docker-build.sh     (same, inside the pinned container)
#
# Output: out/ghostscript.wasm, out/VERSION, out/SHA256SUMS
set -euo pipefail

NAME=ghostscript
. "$(dirname "$0")/common.sh"

CC="$WASI_SDK/bin/clang --target=wasm32-wasip1"

# setjmp/longjmp via exception handling (current proposal form).
SJLJ="-mllvm -wasm-enable-sjlj -mllvm -wasm-use-legacy-eh=false"
# wasi-libc emulations for headers Ghostscript includes (signals are never
# raised; clocks, getpid and mmap get WASI-friendly fallbacks).
EMU="-D_WASI_EMULATED_SIGNAL -D_WASI_EMULATED_PROCESS_CLOCKS -D_WASI_EMULATED_GETPID -D_WASI_EMULATED_MMAN"
EMU_LIBS="-lwasi-emulated-signal -lwasi-emulated-process-clocks -lwasi-emulated-getpid -lwasi-emulated-mman"
CFLAGS_COMMON="-O2 $SJLJ $EMU"

# Reproducible builds: Ghostscript embeds a build time (mkromfs, pack_ps);
# use the upstream commit time instead of the clock.
SOURCE_DATE_EPOCH="$(git -C "$ROOT/upstream/ghostpdl" log -1 --format=%ct)"
export SOURCE_DATE_EPOCH

start
unpack_submodule ghostpdl

echo "== WASI stubs (popen, pclose, mktemp)"
$CC -O2 -c "$ROOT/build/wasi-stubs.c" -o "$WORK/wasi-stubs.o"

echo "== configure"
cd "$WORK/src"
NOCONFIGURE=1 ./autogen.sh >/dev/null
./configure \
  --host=wasm32-unknown-wasi --build="$(gcc -dumpmachine)" \
  CC="$CC" AR="$WASI_SDK/bin/llvm-ar" RANLIB="$WASI_SDK/bin/llvm-ranlib" CCAUX=gcc \
  CFLAGS="$CFLAGS_COMMON" \
  LDFLAGS="$WORK/wasi-stubs.o -lsetjmp $EMU_LIBS -Wl,--strip-all" \
  TARGET_ARCH_FILE="$ROOT/build/arch-wasm32.h" \
  --with-drivers=pdfwrite,ppmraw \
  --without-pcl --without-xps --without-gpdl \
  --without-x --disable-threading --disable-cups --disable-dbus --disable-gtk \
  --disable-fontconfig --disable-contrib --disable-hidden-visibility \
  --without-tesseract --without-libpaper --without-ijs --without-urf \
  --without-pdftoraster \
  > "$WORK/configure.log"

echo "== make (this takes a few minutes)"
make -j"$JOBS" so=no gs > "$WORK/make.log" 2>&1 || { tail -30 "$WORK/make.log"; exit 1; }
cp bin/gs "$OUT/$NAME.wasm"
cd "$ROOT"

finish "ghostpdl $(submodule_version ghostpdl)" "$CFLAGS_COMMON, wasm32-wasip1, command" \
  "devices: pdfwrite, ppmraw (+ bbox, nullpage); resources compiled in (%rom%)"
