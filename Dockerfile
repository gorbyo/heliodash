# syntax=docker/dockerfile:1

# SPDX-License-Identifier: AGPL-3.0-only
# Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

# Build a static binary on the build host's architecture, for the target one.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w \
      -X github.com/gorbyo/heliodash/internal/buildinfo.Version=${VERSION} \
      -X github.com/gorbyo/heliodash/internal/buildinfo.Commit=${COMMIT} \
      -X github.com/gorbyo/heliodash/internal/buildinfo.BuildDate=${BUILD_DATE}" \
    -o /out/heliodash ./cmd/heliodash

FROM alpine:3
# Home Assistant's Supervisor runs this image as the HelioDash add-on, see
# docs/HOME_ASSISTANT.md.
LABEL io.hass.type="addon"
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/heliodash /usr/local/bin/heliodash
# solargo is the project's former name, kept for commands and scripts that
# still call it.
RUN ln -s heliodash /usr/local/bin/solargo
COPY deploy/docker/config.yaml /usr/share/heliodash/config.yaml
COPY LICENSE NOTICE TRADEMARK.md COMMERCIAL.md /usr/share/licenses/heliodash/
COPY LICENSES /usr/share/licenses/heliodash/LICENSES
COPY --chmod=0755 deploy/docker/entrypoint.sh /usr/local/bin/entrypoint.sh

# /data holds config.yaml, the panel password (auth.json), the storm charge
# recovery file and the history database (history.db). It must be writable:
# the web panel saves the config there.
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
