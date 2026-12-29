#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

# Builds the Windows installer into dist/. Needs Go, a C compiler's
# preprocessor, NSIS 3 (makensis) and windres of binutils-mingw-w64-x86-64; run
# it from the repository root:
#
#   sh scripts/windows-installer.sh v0.20.0 [commit]
set -eu

version=$1
commit=${2:-unknown}
info=github.com/gorbyo/heliodash/internal/buildinfo
output="$PWD/dist/HelioDash-Setup-$version.exe"

# Windows wants four numbers; a build without a release number gets zeros.
number=$(printf '%s\n' "$version" | sed -n 's/^v\{0,1\}\([0-9]\{1,5\}\.[0-9]\{1,5\}\.[0-9]\{1,5\}\).*$/\1.0/p')
number=${number:-0.0.0.0}

files=$(mktemp -d)
main=cmd/heliodash/resource_windows_amd64.syso
starter=cmd/heliodash-start/resource_windows_amd64.syso
trap 'rm -rf "$files"; rm -f "$main" "$starter"' EXIT

# resource <output> <file name> [option]: go build links the .syso file of a
# package into its program.
resource() {
  x86_64-w64-mingw32-windres --preprocessor=cc --preprocessor-arg=-E \
    --preprocessor-arg=-xc-header -I deploy/windows -O coff -o "$1" \
    "-DNUMBER=$(printf %s "$number" | tr . ,)" "-DVERSION=\\\"$version\\\"" \
    "-DFILENAME=\\\"$2\\\"" ${3:+"$3"} deploy/windows/program.rc
}
resource "$main" heliodash.exe
resource "$starter" heliodash-start.exe -DSTARTER

export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -o "$files/heliodash.exe" -ldflags "-s -w \
  -X $info.Version=$version -X $info.Commit=$commit \
  -X $info.BuildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)" ./cmd/heliodash
# windowsgui: the starter opens no console window.
go build -trimpath -o "$files/heliodash-start.exe" -ldflags "-s -w -H=windowsgui" ./cmd/heliodash-start

mkdir -p dist
makensis -V2 -WX -INPUTCHARSET UTF8 "-DVERSION=$version" "-DNUMBER=$number" \
  "-DFILES=$files" "-DOUTPUT=$output" deploy/windows/heliodash.nsi
echo "$output"
