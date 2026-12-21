# Home Assistant add-on

HelioDash runs as a Home Assistant add-on on Home Assistant OS and
Supervised installations (amd64 and aarch64). The add-on lives in its own
repository, https://github.com/gorbyo/heliodash-ha-addon, and runs the same
image as Docker: `ghcr.io/gorbyo/heliodash` of the add-on's version.

With Home Assistant Container there are no add-ons: run the image next to
it as described in [DOCKER.md](DOCKER.md).

## What the add-on changes

- **MQTT.** The Supervisor sets `SUPERVISOR_TOKEN` in the add-on. While the
  config's `mqtt.broker` is empty, HelioDash asks the Supervisor for its MQTT
  service, such as the Mosquitto add-on, and connects with that broker's
  credentials. They are kept in memory only, never written to `config.yaml`,
  so new credentials of the Mosquitto add-on are picked up on their own. A
  broker named in the config takes over.
- **Data.** `/data` is the add-on's own folder, with `config.yaml`,
  `auth.json` and `history.db`. Home Assistant's backups include it; the
  add-on stops for a backup (`backup: cold`), so that the SQLite history is
  consistent.
- **Devices.** `uart: true` gives the host's serial adapters;
  `host_dbus: true` gives BlueZ for `bluez_ble` buses.
- **Time zone.** The Supervisor passes Home Assistant's `TZ`.

The panel is on port 8080 (**Open web UI**) and keeps its own password.
It is not yet in Home Assistant's sidebar (Ingress).

## Releasing

Each HelioDash release needs the add-on's `heliodash/config.yaml` `version`
bumped to the same version, after the image of that tag is published.
