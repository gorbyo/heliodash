# Home Assistant

HelioDash works with Home Assistant in two ways: over MQTT from wherever it
runs, and as an add-on inside Home Assistant.

## Entities over MQTT

Writable settings are exposed to Home Assistant as MQTT Discovery controls:

- enum registers are published as `select`,
- numeric writable registers are published as `number`; their step follows the inverter menu where it is coarser than what Modbus takes, such as 5 A for the charge currents,
- times of day, such as the timed charging slots, are published as `text` taking `HH:MM`,
- commands without a state, such as a controller restart, are published as `button`,
- read-only values stay as regular `sensor` entities.

This makes settings such as output source priority or charger source priority writable both from the built-in web panel and directly from Home Assistant.

HelioDash listens to Home Assistant's status topic (`homeassistant/status`,
under the discovery prefix) and publishes discovery and every state again when
Home Assistant comes online. A device deleted in Home Assistant, or a fresh
Home Assistant, gets its entities back after a restart of Home Assistant or a
reload of its MQTT integration, without a restart of HelioDash.

With two devices or more, a **HelioDash System** device carries the combined
power, battery state of charge and energy of the whole installation, ready
for the energy dashboard ([`DEVICES.md`](DEVICES.md#the-heliodash-system-device)).

Its event entity *Notification* carries the
[notifications](NOTIFICATIONS.md#home-assistant), with one device too.

Storm charge adds a Home Assistant `switch`, configurable target SOC, maximum
grid-charge current and timeout `number` entities, plus status, deadline,
remaining-time and estimated-power sensors.

Settings → MQTT and Home Assistant generates a Home Assistant dashboard in YAML. As
in Live data, it has a System tab, with two devices or more, and a tab per
device: System builds the HelioDash System device's live power, today's
energy and energy totals; a device tab its live power, energy, diagnostics,
storm charge and configuration cards. Paste it into a dashboard's raw configuration
editor; the entity IDs follow the names Home Assistant gives MQTT entities.

## Add-on

HelioDash runs as a Home Assistant add-on on Home Assistant OS and
Supervised installations (amd64 and aarch64). The add-on lives in its own
repository, https://github.com/gorbyo/heliodash-ha-addon, and runs the same
image as Docker: `ghcr.io/gorbyo/heliodash` of the add-on's version.

With Home Assistant Container there are no add-ons: run the image next to
it as described in [DOCKER.md](DOCKER.md).

### What the add-on changes

- **MQTT.** The Supervisor sets `SUPERVISOR_TOKEN` in the add-on. While the
  config's `mqtt.broker` is empty, HelioDash asks the Supervisor for its MQTT
  service, such as the Mosquitto add-on, and connects with that broker's
  credentials. They are kept in memory only, never written to `config.yaml`,
  so new credentials of the Mosquitto add-on are picked up on their own. A
  broker named in the config takes over.
- **Data.** The add-on keeps `config.yaml`, `auth.json`, `history.db` and
  `profiles/` in its own folder, `/config` inside the add-on
  (`map: addon_config`), which File editor, Samba and VS Code show as
  `/addon_configs/<slug>/`. An add-on of 0.12.0 or older kept them in its
  hidden `/data`: the first start of a newer one moves them over. Home
  Assistant's backups include the folder; the add-on stops for a backup
  (`backup: cold`), so that the SQLite history is consistent.
- **Devices.** `uart: true` gives the host's serial adapters;
  `host_dbus: true` gives BlueZ for `bluez_ble` buses.
- **Time zone.** The Supervisor passes Home Assistant's `TZ`.

- **Panel in the sidebar (Ingress).** HelioDash trusts Home Assistant's
  login on requests from the Supervisor's Ingress proxy (`172.30.32.2`): an
  administrator of Home Assistant gets the owner's access, any other user
  the guest's, which only looks. No HelioDash password is asked there, and
  the panel offers no log out. The role comes from the `X-Remote-User-Groups`
  header, sent by Supervisor 2026.10.4 and later; with an older Supervisor
  every user is a guest.
- **Port 8080.** The panel is also published on port 8080, for a phone or a
  browser outside Home Assistant, with HelioDash's own password (and guest
  password). Until an administrator sets that password from Home Assistant's
  sidebar (Settings → Security), port 8080 refuses logins and cannot be used to
  set the first password. Turn the port off in the add-on's Network settings
  when the sidebar is enough. Headers like Ingress's are ignored from any
  other address.

- **Dashboard.** With `homeassistant_api: true` the add-on reaches Home
  Assistant's WebSocket API through the Supervisor. In **Settings → MQTT
  and Home Assistant** the owner can create a dashboard, *Solar station* at `/helio-dash`, with a view
  of the system and of each device. The panel builds it as for the YAML
  block, but names each entity by its MQTT unique ID; HelioDash puts in the
  entity IDs Home Assistant's entity registry has for them, so renamed
  entities keep working, and leaves out cards of entities Home Assistant
  does not have yet. The owner's panel then updates the dashboard when it
  changes: on opening, every ten minutes and after a configuration is saved.
  Changes made to it in Home Assistant are overwritten; deleting it there
  stops the updates. `homeassistant.json` next to the config remembers it.

The panel uses relative paths only, so it also works behind any reverse
proxy that serves it under a path prefix.

### Releasing

Each HelioDash release needs the add-on's `heliodash/config.yaml` `version`
bumped to the same version, after the image of that tag is published.
