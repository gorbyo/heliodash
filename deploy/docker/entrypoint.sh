#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

# Start HelioDash with /data/config.yaml, creating it from the container
# template on first start. After that the file is never overwritten.
set -eu

# The SOLARGO_ names are the project's former ones and are still read.
DEFAULT_CONFIG=/data/config.yaml

# A Home Assistant add-on keeps its files in /config, the add-on's folder that
# File editor, Samba and VS Code see as /addon_configs/<slug>. Its /data is
# hidden from them: an add-on that kept them there moves them over once,
# all but the Supervisor's options.json.
if [ -n "${SUPERVISOR_TOKEN:-}" ] && [ -d /config ]; then
  DEFAULT_CONFIG=/config/config.yaml
  if [ ! -f /config/config.yaml ] && [ -f /data/config.yaml ]; then
    # config.yaml goes last: once it is there the move is done, so a move
    # cut short is made again on the next start.
    for item in /data/* /data/.[!.]*; do
      [ -e "$item" ] || continue
      case "$(basename "$item")" in options.json | config.yaml) continue ;; esac
      cp -a "$item" /config/
    done
    cp -a /data/config.yaml /config/config.yaml
    for item in /data/* /data/.[!.]*; do
      [ -e "$item" ] || continue
      [ "$(basename "$item")" = options.json ] && continue
      rm -rf "$item"
    done
    echo "entrypoint: moved the add-on's files from /data to /config"
  fi
fi

CONFIG="${HELIODASH_CONFIG:-${SOLARGO_CONFIG:-$DEFAULT_CONFIG}}"
HELIODASH_MQTT_BROKER="${HELIODASH_MQTT_BROKER:-${SOLARGO_MQTT_BROKER:-}}"

if [ ! -f "$CONFIG" ]; then
  mkdir -p "$(dirname "$CONFIG")"
  cp /usr/share/heliodash/config.yaml "$CONFIG"
  # The broker of a stack, such as tcp://mosquitto:1883. A lone container
  # leaves it empty rather than look up a "mosquitto" host that is not there.
  if [ -n "${HELIODASH_MQTT_BROKER:-}" ]; then
    case "$HELIODASH_MQTT_BROKER" in
      *[!A-Za-z0-9.:/_-]*)
        echo "entrypoint: HELIODASH_MQTT_BROKER has characters a broker URL does not use" >&2
        exit 1
        ;;
    esac
    sed -i "s|^  broker: \"\"\$|  broker: $HELIODASH_MQTT_BROKER|" "$CONFIG"
  fi
  echo "entrypoint: created $CONFIG from the container template"
fi

exec /usr/local/bin/heliodash --config "$CONFIG" "$@"
