#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.
#
# Makes zensical.uk-beta.toml and uk-beta/, which build the documentation of a
# beta for heliodash.org/docs/beta/uk/. Its examples install that beta, not the
# latest release, and its links to the repository lead to the beta's tag:
#
#   sh manual/beta.sh 0.20.0-beta.1
set -eu
version=${1:?the version of the beta}
cd "$(dirname "$0")"
rm -rf uk-beta
cp -r uk uk-beta
find uk-beta -name '*.md' -exec sed -i \
	-e "s#gorbyo/heliodash:latest#gorbyo/heliodash:$version#g" \
	-e "s#\(gorbyo/heliodash/[a-z]*\)/main/#\1/v$version/#g" {} +
{
	echo "# Made by beta.sh from zensical.uk.toml."
	sed -e 's#heliodash\.org/docs/uk/#heliodash.org/docs/beta/uk/#' \
		-e 's#^docs_dir = .*#docs_dir = "uk-beta"#' \
		-e 's#^site_dir = .*#site_dir = "_site/beta/uk"#' zensical.uk.toml
	printf '\n[project.extra]\nbeta = "%s"\n' "$version"
} >zensical.uk-beta.toml
