# HelioDash

English | [Українська](README.uk.md)

[![ci](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml)
[![release](https://github.com/gorbyo/heliodash/actions/workflows/release.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/release.yml)

Open-source, Linux-first solar monitoring and control service in a single Go binary. It polls inverters, batteries (BMS) and meters over Modbus RTU, Modbus TCP or Bluetooth (the host's own adapter or an ESPHome proxy), combines them into one view of the whole system and publishes live telemetry and writable settings to Home Assistant over MQTT.

SRNE inverters have a driver of their own; batteries, meters and other Modbus devices are described by YAML profiles (see [Supported hardware](#supported-hardware)). The goal is a modular, hardware-agnostic platform with support for more inverter and BMS families.

HelioDash grew out of [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) and is now developed as a project of its own; see [Credits](#credits). Up to v0.5 it was called SolarGo: an installation upgrades without changes, see [Upgrading from SolarGo](docs/DEPLOYMENT.md#upgrading-from-solargo).

## Highlights

- single Go binary with embedded web UI,
- YAML-backed configuration with no external database; history in an embedded SQLite file,
- Modbus RTU, transparent RTU-over-TCP, Modbus TCP gateway and Solarman V5 WiFi logger transports, and Bluetooth through the host's own adapter (BlueZ) or an ESPHome proxy for a BMS without a wired bus,
- several devices on one or more buses combined into one system view, with the system battery taken from the inverters or from the BMSes,
- model-aware SRNE profiles: ASF and ASP single-phase, ASP SH3 (SPI H3P) three-phase, and HESP SH3,
- other Modbus devices described by YAML profiles, without code: holding and input registers, 16/32-bit integers, float32, strings, bitfields,
- a Home Assistant add-on ([docs/HOME_ASSISTANT.md](docs/HOME_ASSISTANT.md)) with the panel in Home Assistant's sidebar under its login, automatic Mosquitto broker discovery and a *Solar station* dashboard kept up to date automatically,
- Home Assistant MQTT Discovery for telemetry and writable controls, and a ready Home Assistant dashboard generated in the panel; MQTT is optional, and without a broker HelioDash still polls, keeps the history and serves the panel,
- managed storm charging on SRNE inverters, with target SOC, current limit, timeout, rollback, and manual cancellation; by itself, optionally, in the night zone of the tariff and before a planned outage,
- planned outages (Ukrainian queues from YASNO and outage-data-ua, or any iCalendar) and weather warnings (Meteoalarm, US NWS), with whether the battery lasts through the next outage,
- notifications of outages, a low battery, device faults and silences, and storm charges, in Telegram, through ntfy, Gotify or another webhook, and in Home Assistant ([docs/NOTIFICATIONS.md](docs/NOTIFICATIONS.md)),
- a tariff with the cost of the grid import per day and month, the battery runtime at the present load, and an ampere-hour counter for a battery without a BMS link,
- built-in control panel with live telemetry, history charts (power, battery, energy per day), searchable Modbus data with computed-value labelling, safe writes, inverter clock setting, and serial port discovery,
- an information mode that writes nothing to the devices, the default of a new installation, and a full mode with everything,
- a password for the panel, a view-only guest password, the panel in English and Ukrainian, and on a phone the panel as an app on the home screen,
- release archives for Linux `amd64` and `arm64`, a container image on Docker Hub (`gorbyo/heliodash`) and GHCR with Docker Compose and Podman Quadlet setups, and a `systemd` unit.

## Screenshots

### Live data: the whole system

Power flow, today's energy, the battery groups and the system totals.

![Live data, system view](docs/screenshots/web-panel-live.png)

### Live data: one device

Charts of the last 24 hours and every point the driver reads, grouped by section.

![Live data, device view](docs/screenshots/web-panel-device.png)

### History

![History charts](docs/screenshots/web-panel-history.png)

### Controls

The inverter clock and the writable settings.

![Controls](docs/screenshots/web-panel-controls.png)

### Mobile layout

<img src="docs/screenshots/web-panel-mobile.png" alt="Mobile web panel" width="390">

## Supported hardware

| Device | Profile | Verified on hardware |
|---|---|---|
| SRNE ASF and ASP single-phase inverters (48 V) | `srne/asp` | yes, two ASP48100S200-H |
| SRNE ASP SH3 three-phase inverters, also sold as SPI-8K/10K/12K-H3P | `srne/asp_sh3` | yes, an SPI-12K-H3P; additions made on single-phase units are not |
| SRNE HESP SH3 hybrid three-phase inverters | `srne/hesp_sh3` | no |
| RFN BMS in GSL Energy LiFePO4 packs | `rfn/bms` | yes |
| Seplos BMS V3 (Seplos POLO L), one pack | `seplos/bms_v3` | no |
| Seplos BMS V3, a parallel group over Bluetooth | `seplos/bms_v3_system` | yes, two POLO L packs |
| Eastron SDM120-Modbus meter | `eastron/sdm120` | no |

The SRNE ASP48100S200-H has a USB type B port with a built-in USB-serial
converter: a USB A-B cable to the host is all it takes, no RS485 adapter
([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md#connections)).
HelioDash also runs on a small single-board computer, verified on an Orange
Pi Zero 2W ([`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md#linux-host)).

Any other Modbus device can be added with a YAML profile of its own, without
code ([`docs/PROFILES.md`](docs/PROFILES.md)).

## What it does

The service can run next to the inverter over local USB serial or connect to a serial-to-Ethernet gateway. It removes the need for USB-over-IP forwarding into Home Assistant.

Current scope:

- polls profile-specific SRNE register sets, including per-phase and dual-PV telemetry on supported three-phase models,
- polls several devices, such as inverters, batteries and meters, on one or more buses, and combines them into one system view ([`docs/DEVICES.md`](docs/DEVICES.md)); [`docs/METRICS.md`](docs/METRICS.md) lists the system metrics and how they are combined,
- exposes writable inverter settings through the web panel,
- publishes telemetry to MQTT state topics,
- publishes Home Assistant Discovery for both read-only sensors and writable `select` / `number` / `text` controls and `button` actions,
- keeps everything in a single deployable binary plus one user-managed YAML config file.

## Quick start

On Home Assistant OS or Supervised (`amd64`, `aarch64`), install the
[Home Assistant add-on](docs/HOME_ASSISTANT.md):
[Add to my Home Assistant](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fgorbyo%2Fheliodash-ha-addon),
or add `https://github.com/gorbyo/heliodash-ha-addon` under **Settings →
Add-ons → Add-on store → ⋮ → Repositories**. HelioDash opens in Home
Assistant's sidebar under Home Assistant's own login (administrators get full
access, other users view-only), uses the Mosquitto add-on automatically, and
keeps a *Solar station* dashboard up to date from **HA config**.

With Docker or Podman, the quickest way is the container image from Docker Hub:

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 -e TZ=Europe/Kyiv -v heliodash-data:/data \
  --device /dev/ttyUSB0:/dev/ttyUSB0 \
  gorbyo/heliodash:latest
```

Leave out `--device` for a serial-to-Ethernet gateway or a Solarman data
logger, and open `http://<host>:8080`. [`docs/DOCKER.md`](docs/DOCKER.md)
also runs it with a Mosquitto broker and Home Assistant, with Docker Compose
or Podman Quadlet. Without containers, download the archive for your machine
from [Releases](https://github.com/gorbyo/heliodash/releases) and install it
with the `systemd` unit as [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md)
describes.

To run from the source code with the example config:

```bash
go run ./cmd/heliodash --config ./configs/config.example.yaml
```

The service creates a default YAML config if the target file does not exist.

By default the embedded web panel listens on `http://127.0.0.1:8080`.

The panel asks for a password. The first visit sets it, so open the panel
right after the first start; until then HelioDash logs that it is waiting for
one. A login lasts 30 days in that browser, the header has a Log out button
and Settings changes the password, which logs out every other browser. The
password is stored hashed (PBKDF2-SHA256) in `auth.json` next to the
configuration file. To reset a forgotten one, run `heliodash password -config
<config.yaml>`, type the new password and restart HelioDash; in the container,
`podman exec -it heliodash heliodash password -config /data/config.yaml`. The
panel serves plain HTTP: on an untrusted network put it behind HTTPS.

HelioDash has two modes, chosen in Settings → General or with `mode:` in the
configuration:

- **information**, which a new installation starts in: the dashboard, the
  device views, the history and the outages. HelioDash writes nothing to the
  devices: no controls or RAW data in the panel, no storm charge, no night or
  before-outage charge and no clock correction, and the service refuses such
  writes from the API and from MQTT too. Home Assistant gets the sensors of
  the main metrics only; the other entities are removed from it.
- **full**: everything. Turning it on asks to confirm that wrong settings
  can damage the battery or the inverter, or void its warranty. A
  configuration from before the modes, without `mode:`, is full, so an
  update takes nothing away.

Settings → General can also set a guest password. A guest only looks: the
system as a whole, the history and the outages, without the device tabs
and battery groups, settings, controls, RAW data, the efficiency and
losses, or the services' problems. The service gives a guest's login no addresses, MQTT topics or
error texts, and refuses it anything else. A new guest password, or turning it off, logs every guest out
and leaves the owner logged in.

On a phone the panel can be put on the home screen: Share → Add to Home
Screen in Safari, or the menu's Install app / Add to Home screen in Chrome.
It then opens full screen with its own icon. Chrome installs it as an app
over HTTPS only (or on `localhost`); over plain HTTP it adds a shortcut that
opens in the browser.

The web panel speaks English and Ukrainian. It follows the browser's language
and has a switch in its header; the choice is kept in the browser. Point names,
sections and text values from the drivers are translated in the panel only:
MQTT and Home Assistant keep the English names. To add a language, copy
[`web/dist/locales/uk.js`](web/dist/locales/uk.js), whose keys are the English
text, translate its values and list the language in
[`web/dist/i18n.js`](web/dist/i18n.js) and the page's scripts.

## Configuration

See [`configs/config.example.yaml`](configs/config.example.yaml).

On Linux, prefer stable serial symlinks from `/dev/serial/by-path/` or `/dev/serial/by-id/` instead of raw `/dev/ttyUSB*` names whenever possible.

The configuration lists `buses` (serial ports or gateways) and the `devices`
on them; several devices can share one RS485 line with different slave IDs.
See [`docs/DEVICES.md`](docs/DEVICES.md).

Serial-over-Ethernet converters are supported by setting a bus `port` to a TCP endpoint such as `tcp://192.168.6.50:502`. Use `network_protocol: rtu_over_tcp` for transparent serial servers, or `network_protocol: modbus_tcp` when the converter is configured as a Modbus TCP gateway. Solarman WiFi data loggers (LSW-3 and similar) are reached with `network_protocol: solarman_v5`, a `tcp://<logger>:8899` port and the logger's `logger_serial` (see [`docs/DEVICES.md`](docs/DEVICES.md#solarman-wifi-data-loggers)). A BMS with Bluetooth, such as a Seplos BMS V3, can be read through an ESPHome Bluetooth proxy with `network_protocol: esphome_ble` (see [`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-through-an-esphome-proxy)), or through the host's own Bluetooth adapter with `network_protocol: bluez_ble` (see [`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-on-the-hosts-own-adapter)).

Each device names its YAML profile, `vendor/model`, which describes its
points and behaviour; see [`docs/PROFILES.md`](docs/PROFILES.md).
`heliodash profile export` and `heliodash profile check` help to write a
profile of your own. For SRNE inverters:

- `srne/asp` for ASF and ASP single-phase off-grid inverters (48 V), which
  report their AC phase as phase C,
- `srne/asp_sh3` for ASP SH3 three-phase off-grid inverters, sold also as
  SPI-8K/10K/12K-H3P,
- `srne/hesp_sh3` for HESP SH3 hybrid/on-grid three-phase inverters.

A configuration from before v0.7.0 names a `driver`; it is refused with the
profile that replaces it (see
[`docs/PROFILES.md`](docs/PROFILES.md#upgrading-from-v06)).

[`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md) lists the models of
both ASP profiles and what each reads.

Storm charge works on every SRNE profile (`srne/asp`, `srne/asp_sh3`,
`srne/hesp_sh3`); it has been run on an ASP SH3 only so far. No SRNE model has
a storm charge of its own: HelioDash builds it on the timed utility-charging
function. Its defaults are configured under `storm_charge`. An active session
temporarily enables timed utility charging, applies the
selected battery-side current limit and target SOC, then restores the exact
previous schedule and settings after reaching the target, timing out, losing
the grid, encountering a fault, or being cancelled manually. Crash recovery
data is written automatically next to the main config as
`<config>.storm-charge-state.yaml`.

The Controls view can read and set the inverter's local wall clock. The panel
uses the browser's local date and time rather than the server timezone, and a
write is always explicit. A correct inverter clock is required for daily
counters and the built-in timed charging schedule.

The probe command uses the same transports, for example:

```bash
go run ./cmd/modbus-probe --port tcp://192.168.6.50:502 --network-protocol rtu_over_tcp --slave 1 --address 0x0100 --count 1
```

HelioDash keeps minute averages of the canonical metrics for 30 days and hourly
ones for good, in `history.db` next to the config; see
[`docs/HISTORY.md`](docs/HISTORY.md).

Deployment details and a ready-to-use `systemd` unit are documented in [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

To run HelioDash in a container, or to try it with a Mosquitto broker and Home
Assistant, use the Docker Compose stack or the Podman Quadlet units described
in [`docs/DOCKER.md`](docs/DOCKER.md).

Hardware-specific operating notes are in
[`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md); the manuals they
rely on, with their sources and checksums, are listed in
[`docs/reference/README.md`](docs/reference/README.md).

## HTTP API

- `GET /healthz`
- `GET /api/v1/auth`
- `POST /api/v1/auth/setup`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`
- `POST /api/v1/auth/password`
- `POST /api/v1/auth/guest`, with `{"password": ""}` to turn guest access off
- `GET /api/v1/status`
- `GET /api/v1/config`
- `PUT /api/v1/config`
- `GET /api/v1/serial/ports`
- `GET /api/v1/profiles`
- `POST /api/v1/registers/{id}/write`
- `GET /api/v1/storm-charge`
- `PUT /api/v1/storm-charge/settings`
- `POST /api/v1/storm-charge/start`
- `POST /api/v1/storm-charge/cancel`
- `GET /api/v1/inverter/clock`
- `POST /api/v1/inverter/clock`
- `GET /api/v1/history`
- `GET /api/v1/history/energy`
- `GET /api/v1/events`
- `PUT /api/v1/outages/expected`
- `GET /api/v1/notifications`
- `POST /api/v1/notifications/test`
- `POST /api/v1/notifications/telegram/chats`

`/api/v1/status` returns runtime service state, the configured devices, the
combined system metrics and the telemetry of one device. It, the register
write and the clock endpoints take `?device=<id>` and otherwise address the
first device. The history endpoints are described in
[`docs/HISTORY.md`](docs/HISTORY.md).

Every endpoint but `/healthz` and `/api/v1/auth*` needs the session cookie
that a login sets, and answers 401 without it. A guest's login may only read
the status, the configuration without addresses or secrets, the profiles,
the history, the grid cost, the outages and the storm charge state, and gets
403 for the rest. After five wrong passwords in
a row an address waits a minute, then twice as long after each further one, up
to 15 minutes.

## Home Assistant integration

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
for the energy dashboard ([`docs/DEVICES.md`](docs/DEVICES.md#the-heliodash-system-device)).

Its event entity *Notification* carries the
[notifications](docs/NOTIFICATIONS.md#home-assistant), with one device too.

Storm charge adds a Home Assistant `switch`, configurable target SOC, maximum
grid-charge current and timeout `number` entities, plus status, deadline,
remaining-time and estimated-power sensors.

The panel's HA config view generates a Home Assistant dashboard in YAML. As
in Live data, it has a System tab, with two devices or more, and a tab per
device: System builds the HelioDash System device's live power, today's
energy and energy totals; a device tab its live power, energy, diagnostics,
storm charge and configuration cards. Paste it into a dashboard's raw configuration
editor; the entity IDs follow the names Home Assistant gives MQTT entities.

## Credits

HelioDash is derived from [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) by Tomasz Skręt, licensed under the Apache License 2.0, which laid down the SRNE register map, the MQTT bridge and the web panel that HelioDash builds on. [`NOTICE`](NOTICE) records the attribution.

Thanks to the community members and open-source projects that helped establish the protocol and register groundwork used during this implementation:

- Home Assistant community discussion: <https://community.home-assistant.io/t/integrating-srne-mppt-inverter-with-ha/490475/103?page=4>
- `cole8888/SRNE-Solar-Charge-Controller-Monitor`: <https://github.com/cole8888/SRNE-Solar-Charge-Controller-Monitor>
- `SeByDocKy/myESPhome`: <https://github.com/SeByDocKy/myESPhome>
- `SRNE_MODBUS Protocol V3.9` document referenced through the ESPHome repository

## Project

- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md): how the parts fit together.
- [`ROADMAP.md`](ROADMAP.md): what is planned next.
- [`CHANGELOG.md`](CHANGELOG.md): what changed in each release.
- [`CONTRIBUTING.md`](CONTRIBUTING.md): how to propose a change.
- [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md): how we treat each other.
- [`SECURITY.md`](SECURITY.md): how to report a vulnerability privately.
- [`TRADEMARK.md`](TRADEMARK.md): brand and trademark policy for the HelioDash name and logo.
- [`COMMERCIAL.md`](COMMERCIAL.md): commercial and white-label licensing.
- [`docs/RELEASE_CHECKLIST.md`](docs/RELEASE_CHECKLIST.md): how a release is made.

Work happens on the `dev` branch; `main` holds the released code. CI runs on
both and on pull requests, and a `v*` tag builds a release with Linux
`amd64` and `arm64` archives and their checksums.

## License

Dual-licensed:

- **Open source:** `AGPL-3.0-only` — see [`LICENSE`](LICENSE) and additional
  attribution/trademark terms under Section 7 in [`NOTICE`](NOTICE) and
  [`TRADEMARK.md`](TRADEMARK.md).
- **Commercial:** a separate commercial license is available for proprietary,
  white-label, or non-AGPL commercial use — see [`COMMERCIAL.md`](COMMERCIAL.md).

Portions derived from `SPDG/srne-inverter-to-mqtt` carry their Apache-2.0
attribution in [`NOTICE`](NOTICE) and [`LICENSES/Apache-2.0.txt`](LICENSES/Apache-2.0.txt).
Earlier releases published before this license change remain under Apache-2.0.
