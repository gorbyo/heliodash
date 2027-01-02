# HelioDash

English | [Українська](README.uk.md)

[![ci](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml)
[![release](https://github.com/gorbyo/heliodash/actions/workflows/release.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/release.yml)

**Self-hosted monitoring and control for a solar station.** One Go binary reads inverters, battery BMSes and energy meters over Modbus and Bluetooth, combines them into one view of the station, keeps the history in SQLite, serves a web panel and publishes everything to Home Assistant over MQTT. No cloud, no account.

A plain-language introduction is on the [website](https://heliodash.org).

![The web panel: energy flow, today's totals and the battery groups](docs/screenshots/web-panel-live.png)

More screenshots are in [docs/PANEL.md](docs/PANEL.md#screenshots).

## How it works

```mermaid
flowchart LR
  I[Inverters] --> H
  B[Battery BMSes] --> H
  M[Meters] --> H
  H[HelioDash<br/>polling, system view, automation]
  H <--> P[Web panel, HTTP API]
  H <--> Q[MQTT, Home Assistant]
  H --> S[(SQLite history)]
  H --> N[Telegram, ntfy, Gotify, webhook]
```

Every device is described by a YAML profile that maps its registers to
vendor-neutral metrics. The core works with those metrics only, so a new
Modbus device needs a profile, not code.
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) has the details.

## Features

**Connections**
- Modbus RTU over a serial port, RTU over TCP, Modbus TCP
- Solarman V5 WiFi data loggers (LSW-3 and similar), and newer Deye loggers over Modbus TCP
- Bluetooth through the host's own adapter (BlueZ) or an ESPHome proxy

**Station**
- several inverters, batteries and meters combined into [one system view](docs/DEVICES.md#the-system-view)
- battery runtime at the present load, and an ampere-hour counter for a battery without a BMS link
- minute history for 30 days and hourly history for good; energy per day, grid cost by tariff

**Outages and automation**
- planned outages from YASNO, outage-data-ua or any iCalendar, and weather warnings from Meteoalarm or the US NWS
- grid charging on SRNE inverters by hand, in the night zone or before an outage, with the previous settings restored afterwards
- [notifications](docs/NOTIFICATIONS.md) of outages, a low battery, device faults and silent devices

**Upkeep**
- [profiles of your own](docs/PANEL.md#own-device-profiles) added and checked in the panel, and a connection test before saving
- [backup and restore](docs/PANEL.md#backup-and-restore) of the whole installation in one file
- an [audit log](docs/HISTORY.md#audit-log) of every write and changed setting, and a diagnostics file for bug reports

**Integration**
- Home Assistant through MQTT Discovery, sensors and writable controls, or as an [add-on](docs/HOME_ASSISTANT.md#add-on) with the panel in the sidebar
- a JSON [HTTP API](docs/API.md)
- MQTT is optional: without a broker the panel, history and automation still work

## Supported hardware

| Device | Profile | Verified on hardware |
|---|---|---|
| SRNE ASF and ASP single-phase inverters (48 V) | `srne/asp` | yes, two ASP48100S200-H |
| SRNE ASP SH3 three-phase inverters, also sold as SPI-8K/10K/12K-H3P | `srne/asp_sh3` | yes, an SPI-12K-H3P; additions made on single-phase units are not |
| SRNE HESP single-phase hybrid inverters (3.6-12 kW), telemetry only | `srne/hesp` | no, try it and tell us |
| SRNE HESP SH3 hybrid three-phase inverters | `srne/hesp_sh3` | no |
| RFN BMS in GSL Energy LiFePO4 packs | `rfn/bms`, `rfn/bms_battery` or `rfn/bms_pack` for each battery of a group | yes |
| Seplos BMS V3 (Seplos POLO L), one pack | `seplos/bms_v3` | yes, two POLO L packs over Bluetooth |
| Seplos BMS V3, linked packs over RS485, listening | `seplos/bms_v3_listen` | yes, two POLO L packs |
| Seplos BMS V3, a parallel group over Bluetooth | `seplos/bms_v3_system` | yes, two POLO L packs |
| Deye SUN-SG LP1 single-phase hybrid inverters, telemetry only | `deye/sg_lp1` | main values match on a SUN-8K-SG05LP1-EU-AM2-P without a grid; the grid's are not checked |
| Deye SUN-SG LP3 three-phase low-voltage hybrid inverters, telemetry only | `deye/sg_lp3` | no, try it and tell us |
| SANDISOLAR SD-4862W single-phase off-grid inverters over RS485, telemetry only | `sandisolar/offgrid` | no, try it and tell us |
| Voltronic Axpert KS, MKS to MKS IV, V, VM III and IV, MS, MSX, KING, MAX and MAX II, PIP-GK and PIP-MK off-grid inverters over USB or RS232 (protocol PI30), telemetry only | `voltronic/pi30`, `voltronic/pi30_king`, `voltronic/pi30_max`, `voltronic/pi30_vm` | no, try it and tell us |
| JBD (Jiabaida) smart BMS over RS485, UART or Bluetooth, telemetry only, not the UP series | `jbd/bms`, `jbd/bms_16s` | no, try it and tell us |
| JK (Jikong) BMS of the JK-PB series over RS485, 16 cells, telemetry only | `jk/pb`, `jk/pb_listen` for linked ones | reads on a JK-PB2A20P |
| PACE BMS over RS485 in the protocol PACE_MODBUS, 16 cells, telemetry only | `pace/bms` | no, try it and tell us |
| PACE BMS over RS232 or RS485 in its ASCII protocol 2.5, telemetry only | `pace/ascii`, `pace/ascii_16s` | no, try it and tell us |
| Eastron SDM120-Modbus meter | `eastron/sdm120` | no |

The ASP48100S200-H connects with a plain USB A-B cable, without an RS485
adapter; see [docs/inverters/srne/ASP.md](docs/inverters/srne/ASP.md#connections).
For any other Modbus device, write a profile:
[docs/PROFILES.md](docs/PROFILES.md).

HelioDash runs on Linux `amd64` and `arm64`, even on low-end hardware such as
an Orange Pi Zero 2W, and on 64-bit Windows 10 and later.

## Installation

### Docker or Podman

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 -e TZ=Europe/Kyiv -v heliodash-data:/data \
  --device /dev/ttyUSB0:/dev/ttyUSB0 \
  docker.io/gorbyo/heliodash:latest
```

Leave out `--device` when the devices are reached over the network. Podman
Quadlet units are in [docs/DOCKER.md](docs/DOCKER.md#podman-quadlet).

### Docker Compose

Save this as `docker-compose.yml` in an empty directory:

```yaml
services:
  heliodash:
    image: docker.io/gorbyo/heliodash:latest
    container_name: heliodash
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      TZ: Europe/Kyiv
    volumes:
      - ./data:/data:Z
    devices:                          # leave out for devices on the network
      - /dev/ttyUSB0:/dev/ttyUSB0
```

Start it there, and later update it the same way:

```bash
mkdir -p data
docker compose pull
docker compose up -d
```

The settings and the history stay in `data`. No MQTT broker or Home Assistant
yet? [`deploy/docker`](deploy/docker) has a stack with both, see
[docs/DOCKER.md](docs/DOCKER.md#all-in-one-stack).

### Home Assistant add-on

On Home Assistant OS or Supervised,
[add the repository](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fgorbyo%2Fheliodash-ha-addon)
`https://github.com/gorbyo/heliodash-ha-addon` and install the add-on; see
[docs/HOME_ASSISTANT.md](docs/HOME_ASSISTANT.md#add-on).

### Binary with systemd

Take the archive from
[Releases](https://github.com/gorbyo/heliodash/releases) and follow
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

### Windows

Take `HelioDash-Setup-<version>.exe` from
[Releases](https://github.com/gorbyo/heliodash/releases); it is there from
version 0.20 on, its betas (Pre-release) included. HelioDash runs as a service,
from the start of the computer, and the installer keeps the settings and the history
apart from the program; see [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md#windows).

### First start

Open `http://<host>:8080` and set the panel's password right away: the
first visitor sets it. In the add-on, open the panel from Home Assistant's
sidebar instead.

## Configuration

The panel's Settings edit everything, and the same is in one YAML file:

```yaml
mode: information        # reads only; full also allows writes

buses:
  - id: main
    port: /dev/ttyUSB0   # or tcp://host:port
    network_protocol: rtu

devices:
  - id: inverter
    name: SRNE inverter
    bus: main
    slave_id: 1
    profile: srne/asp

mqtt:
  broker: tcp://192.168.1.10:1883   # empty runs without MQTT
```

[configs/config.example.yaml](configs/config.example.yaml) shows every
section, and [docs/DEVICES.md](docs/DEVICES.md) explains them.

## Safety and access

- A new installation starts in **information mode** and writes nothing to the
  devices. Controls need full mode, turned on in Settings.
- Every write is checked against the setting's range and rules, then read
  back to confirm it.
- The panel has an owner's password and an optional view-only
  [guest password](docs/PANEL.md#guest-access).
- The panel serves plain HTTP: on an untrusted network put it behind HTTPS.

Wrong inverter settings can damage the battery or the inverter, or void its
warranty.

## Documentation

New to HelioDash? The [user guide](https://heliodash.org/docs/uk/) leads from
installation to the first readings; it is in Ukrainian for now. The technical
reference:

| Page | About |
|---|---|
| [DEVICES](docs/DEVICES.md) | Buses, devices, system view, outages, tariff, charging |
| [PROFILES](docs/PROFILES.md) | Writing a YAML profile for a device |
| [PANEL](docs/PANEL.md) | Password, modes, guest access, phone, languages |
| [HOME_ASSISTANT](docs/HOME_ASSISTANT.md) | MQTT entities and the add-on |
| [NOTIFICATIONS](docs/NOTIFICATIONS.md) | Telegram, ntfy, Gotify, webhooks |
| [HISTORY](docs/HISTORY.md) · [METRICS](docs/METRICS.md) | What is stored, and the canonical metrics |
| [DOCKER](docs/DOCKER.md) · [DEPLOYMENT](docs/DEPLOYMENT.md) | Installing and upgrading, also from SolarGo |
| [API](docs/API.md) · [ARCHITECTURE](docs/ARCHITECTURE.md) | HTTP endpoints, and how the parts fit |

## Development

```bash
go run ./cmd/heliodash --config ./configs/config.example.yaml
go test ./...
```

The panel in `web/dist` is plain HTML, CSS and JavaScript without a build
step. Work happens on `dev`; `main` holds the released code.

- [CONTRIBUTING.md](CONTRIBUTING.md): how to propose a change, and the [code of conduct](CODE_OF_CONDUCT.md)
- [ROADMAP.md](ROADMAP.md) and [CHANGELOG.md](CHANGELOG.md): what is planned and what changed
- [SECURITY.md](SECURITY.md): how to report a vulnerability privately
- [docs/RELEASE_CHECKLIST.md](docs/RELEASE_CHECKLIST.md): how a release is made

## Credits

HelioDash, called SolarGo up to v0.5, is derived from [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) by Tomasz Skręt, licensed under the Apache License 2.0, which laid down the SRNE register map, the MQTT bridge and the web panel that HelioDash builds on. [`NOTICE`](NOTICE) records the attribution.

Thanks to the community members and open-source projects that helped establish the protocol and register groundwork used during this implementation:

- Home Assistant community discussion: <https://community.home-assistant.io/t/integrating-srne-mppt-inverter-with-ha/490475/103?page=4>
- `cole8888/SRNE-Solar-Charge-Controller-Monitor`: <https://github.com/cole8888/SRNE-Solar-Charge-Controller-Monitor>
- `SeByDocKy/myESPhome`: <https://github.com/SeByDocKy/myESPhome>
- `SRNE_MODBUS Protocol V3.9` document referenced through the ESPHome repository

## License

`AGPL-3.0-only`, see [`LICENSE`](LICENSE), with additional attribution and
trademark terms under Section 7 in [`NOTICE`](NOTICE) and
[`TRADEMARK.md`](TRADEMARK.md). Commercial use is free too, under the same
terms.

Portions derived from `SPDG/srne-inverter-to-mqtt` carry their Apache-2.0
attribution in [`NOTICE`](NOTICE) and [`LICENSES/Apache-2.0.txt`](LICENSES/Apache-2.0.txt).
Releases up to 0.13.3 remain under Apache-2.0.
