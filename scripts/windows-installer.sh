#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

# Builds the Windows installer into dist/. Needs Go and NSIS 3 (makensis); run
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

files=$(mktemp -d)
trap 'rm -rf "$files"' EXIT
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -o "$files/heliodash.exe" -ldflags "-s -w \
  -X $info.Version=$version -X $info.Commit=$commit \
  -X $info.BuildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)" ./cmd/heliodash
# windowsgui: the starter opens no console window.
go build -trimpath -o "$files/heliodash-start.exe" -ldflags "-s -w -H=windowsgui" ./cmd/heliodash-start

mkdir -p dist
makensis -V2 -WX -INPUTCHARSET UTF8 "-DVERSION=$version" "-DNUMBER=${number:-0.0.0.0}" \
  "-DFILES=$files" "-DOUTPUT=$output" deploy/windows/heliodash.nsi
echo "$output"
