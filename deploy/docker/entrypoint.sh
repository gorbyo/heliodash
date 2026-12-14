#!/bin/sh
# Start SolarGo with /data/config.yaml, creating it from the container
# template on first start. After that the file is never overwritten.
set -eu

CONFIG="${SOLARGO_CONFIG:-/data/config.yaml}"

if [ ! -f "$CONFIG" ]; then
  mkdir -p "$(dirname "$CONFIG")"
  cp /usr/share/solargo/config.yaml "$CONFIG"
  echo "entrypoint: created $CONFIG from the container template"
fi

exec /usr/local/bin/solargo --config "$CONFIG" "$@"
