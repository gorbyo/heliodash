#!/bin/sh
# Start SolarGo with /data/config.yaml, creating it from the container
# template on first start. After that the file is never overwritten.
set -eu

CONFIG="${SOLARGO_CONFIG:-/data/config.yaml}"

if [ ! -f "$CONFIG" ]; then
  mkdir -p "$(dirname "$CONFIG")"
  cp /usr/share/solargo/config.yaml "$CONFIG"
  # The broker of a stack, such as tcp://mosquitto:1883. A lone container
  # leaves it empty rather than look up a "mosquitto" host that is not there.
  if [ -n "${SOLARGO_MQTT_BROKER:-}" ]; then
    case "$SOLARGO_MQTT_BROKER" in
      *[!A-Za-z0-9.:/_-]*)
        echo "entrypoint: SOLARGO_MQTT_BROKER has characters a broker URL does not use" >&2
        exit 1
        ;;
    esac
    sed -i "s|^  broker: \"\"\$|  broker: $SOLARGO_MQTT_BROKER|" "$CONFIG"
  fi
  echo "entrypoint: created $CONFIG from the container template"
fi

exec /usr/local/bin/solargo --config "$CONFIG" "$@"
