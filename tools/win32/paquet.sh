#!/bin/bash
# Copyright 2026 ZokasTech
# SPDX-License-Identifier: Apache-2.0
# Construit la version Windows 32 bits : COLOSSE, et llama-server que le projet
# llama.cpp ne publie pas pour ces systèmes. À lancer sous Linux, après « make dist ».
#   apt install g++-mingw-w64-i686-posix cmake zip
#   bash tools/win32/paquet.sh [dossier de travail]
set -euo pipefail
LLAMA=4ad6576f7e67ee72ca812e6619a0333302aafc8f # version de llama.cpp, sans modification
cd "$(dirname "$0")/../.."; HERE=$PWD; W=${1:-$(mktemp -d)}; mkdir -p "$W"
if [ ! -f "$W/llama/CMakeLists.txt" ]; then
  git init -q "$W/llama"; git -C "$W/llama" fetch -q --depth 1 https://github.com/ggml-org/llama.cpp "$LLAMA"; git -C "$W/llama" checkout -q FETCH_HEAD
fi
# SSE4.2 : tout processeur vendu depuis 2009. Win32 en mode 2 Go, comme le système.
F="-msse2 -mfpmath=sse -D_WIN32_WINNT=0x0A00 -D_FILE_OFFSET_BITS=64"
cmake -S "$W/llama" -B "$W/b" -DCMAKE_TOOLCHAIN_FILE="$HERE/tools/win32/mingw.cmake" -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
  -DGGML_NATIVE=OFF -DGGML_SSE42=ON -DGGML_AVX=OFF -DGGML_AVX2=OFF -DGGML_FMA=OFF -DGGML_F16C=OFF -DGGML_BMI2=OFF -DGGML_OPENMP=OFF \
  -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF -DLLAMA_OPENSSL=OFF -DLLAMA_BUILD_UI=OFF \
  "-DCMAKE_CXX_FLAGS=$F" "-DCMAKE_C_FLAGS=$F -include $HERE/tools/win32/compat.h" "-DCMAKE_EXE_LINKER_FLAGS=-static -Wl,--large-address-aware" > "$W/cmake.log"
make -C "$W/b" -j"$(nproc)" llama-server > "$W/make.log" 2>&1 || { grep -m5 error "$W/make.log"; exit 1; }
P="$W/colosse-windows-32bits"; rm -rf "$P"; mkdir -p "$P/moteur"
cp dist/colosse-windows-x86.exe "$P/colosse.exe"
cp "$W/b/bin/llama-server.exe" "$P/moteur/"; i686-w64-mingw32-strip "$P/moteur/llama-server.exe"
cp "$W/llama/LICENSE" "$P/moteur/LICENCE-llama.cpp.txt"; cp LICENSE NOTICE "$P/"
printf 'ZOKAS COLOSSE pour Windows 10, 32 bits\r\n\r\nExtrayez tout le dossier, puis double-cliquez sur colosse.exe.\r\nGardez le dossier « moteur » à côté du programme.\r\nVotre navigateur ouvre http://127.0.0.1:17900.\r\n\r\nTexte seulement : les images et les vidéos demandent un Windows 64 bits.\r\n' > "$P/LISEZMOI.txt"
rm -f dist/colosse-windows-x86.exe dist/colosse-windows-32bits.zip
(cd "$W" && zip -qr "$HERE/dist/colosse-windows-32bits.zip" colosse-windows-32bits)
(cd dist && sha256sum colosse-* > SHA256SUMS.txt)
