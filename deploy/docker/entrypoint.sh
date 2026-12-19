#!/bin/sh
# Start HelioDash with /data/config.yaml, creating it from the container
# template on first start. After that the file is never overwritten.
set -eu

# The SOLARGO_ names are the project's former ones and are still read.
CONFIG="${HELIODASH_CONFIG:-${SOLARGO_CONFIG:-/data/config.yaml}}"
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
