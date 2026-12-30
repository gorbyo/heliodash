# Deployment

## Linux host

The service can run on a Linux machine connected to the inverter over local USB serial or through a serial-to-Ethernet converter. This page installs the release binary with systemd; to run HelioDash in a container with Docker Compose or Podman Quadlet, see [DOCKER.md](DOCKER.md).

Recommended:

- local Modbus RTU over `/dev/serial/by-path/...`, transparent RTU-over-TCP, or a Modbus TCP gateway,
- local systemd service,
- MQTT broker reachable over LAN or VPN,
- Home Assistant consuming MQTT Discovery remotely.

A small single-board computer is enough. HelioDash is verified on an Orange Pi
Zero 2W (Allwinner H618, 2 GB) running DietPi (Debian 13, arm64) with the
container image from Docker Hub, and runs a whole installation there: two
SRNE inverters, one through its USB port and one through a network gateway,
two BMSes through gateways and a Seplos BMS V3 group over the board's own
Bluetooth (see [DEVICES.md](DEVICES.md#bluetooth-on-the-hosts-own-adapter)).
It used about 15 MB of memory and about 2% of one core in that first test
(0.19 on a PC takes 30 to 40 MB), kept every minute of
the history over its first night (with the Seplos then read through an
ESPHome proxy), and came back by itself after a reboot.
A Solarman data logger works there too. The Armbian image for that board
did not boot on the unit tested; DietPi did at once.

MQTT is optional. With `mqtt.broker` empty HelioDash runs on its own: it polls
the devices, keeps the history, serves the web panel and runs storm charge,
and publishes nothing. The panel header shows MQTT as off, in grey. Set the
broker later, in the panel's Settings or the YAML file, to add Home
Assistant.

## Files

- binary: `/opt/heliodash/heliodash`
- config: `/etc/heliodash/config.yaml`
- web panel password hash and session key: `/etc/heliodash/auth.json`
- automatic storm-charge recovery state: `/etc/heliodash/config.yaml.storm-charge-state.yaml`
- history database: `/etc/heliodash/history.db` (see [HISTORY.md](HISTORY.md))
- configuration backups: `/etc/heliodash/backups/`
- systemd unit: `/etc/systemd/system/heliodash.service`

Each save from the web panel that changes something first copies the
current `config.yaml` to `backups/config-<UTC time>.yaml` next to it, readable
by its owner only, and keeps the newest 20. The service log lists what
changed, such as `configuration changed: buses[charger].port:
tcp://10.45.6.12:8002 -> tcp://10.45.6.12:8001`; passwords and keys show only
as "changed". To undo a save, stop the service, copy a backup over
`config.yaml` and start it again.

To save the whole installation or move it to another machine, see
[Backup and restore](PANEL.md#backup-and-restore).

A ready-to-use unit file is included at [`deploy/systemd/heliodash.service`](../deploy/systemd/heliodash.service).

## Install

1. Create directories:

```bash
sudo mkdir -p /opt/heliodash /etc/heliodash
```

2. Copy the binary and example config:

```bash
sudo install -m 0755 heliodash /opt/heliodash/heliodash
sudo install -m 0644 configs/config.example.yaml /etc/heliodash/config.yaml
```

3. Edit the config:

- set the device `profile` to `srne/asp`, `srne/asp_sh3`, `srne/hesp_sh3` or another [profile](PROFILES.md),
- set the bus `port` to the local serial port or a `tcp://host:port` endpoint,
- set the bus `network_protocol` to `rtu`, `rtu_over_tcp`, `modbus_tcp`, `solarman_v5` (a Solarman WiFi data logger, see [DEVICES.md](DEVICES.md#solarman-wifi-data-loggers)), `esphome_ble` (Bluetooth through an ESPHome proxy, see [DEVICES.md](DEVICES.md#bluetooth-through-an-esphome-proxy)), or `bluez_ble` (Bluetooth on the host's own adapter, see [DEVICES.md](DEVICES.md#bluetooth-on-the-hosts-own-adapter)),
- add further devices if needed, see [DEVICES.md](DEVICES.md),
- set MQTT broker credentials, or leave `mqtt.broker` empty to run without MQTT,
- set the listen address for the embedded panel.

4. Install the systemd unit:

```bash
sudo install -m 0644 deploy/systemd/heliodash.service /etc/systemd/system/heliodash.service
sudo systemctl daemon-reload
sudo systemctl enable --now heliodash.service
```

5. Verify:

```bash
systemctl status heliodash.service
curl http://127.0.0.1:8080/healthz
```

6. Open the web panel and set its password: the first visitor sets it. To
   reset a forgotten one:

```bash
sudo /opt/heliodash/heliodash password -config /etc/heliodash/config.yaml
sudo systemctl restart heliodash.service
```

## Notes

- Prefer `/dev/serial/by-path/...` or `/dev/serial/by-id/...` over `/dev/ttyUSB*`.
- For Ethernet converters, use `rtu_over_tcp` in transparent server mode or `modbus_tcp` when the converter performs Modbus TCP-to-RTU translation.
- If port `8080` is already occupied, change `http.listen` in the YAML config, or the port in
  Settings → General → Access to the panel.
- The service publishes MQTT availability and Home Assistant Discovery automatically after connect.
- The storm-charge recovery file is created atomically with mode `0600` when a session starts. Keep it next to the config and do not edit it manually while the service is running.

## Windows

`HelioDash-Setup-<version>.exe` from the
[releases](https://github.com/gorbyo/heliodash/releases), version 0.20 or later, installs HelioDash as a
Windows service on a 64-bit Windows 10 or later. It needs an administrator. It is
not signed, so Windows warns of an unknown publisher.

- program: `%ProgramFiles%\HelioDash`
- settings, password, history, own profiles and log: `%ProgramData%\HelioDash`.
  Only administrators can read them, as the settings have passwords.

The service starts with the computer, before anyone signs in, and goes on after
they sign out. Windows starts it again when it fails. It does not read the devices
while the computer sleeps: turn sleep off on a computer that watches the station.
It runs as `LocalService`, an account with few rights.

The Start menu opens the panel, restarts and stops HelioDash and opens the data
folder; restarting and stopping ask for an administrator. A new installation takes
port 8080, or the next free one if another program has it. When the port is taken
later, HelioDash offers a free one as it is started from the Start menu. The log is
`heliodash.log`; when it grows past 1 MB, the next start keeps it as
`heliodash.old.log`.

The installer allows HelioDash in Windows Firewall on private networks. Other
devices reach the panel once it is opened to the home network in the settings, and
only if Windows has that network as private.

To update, run the newer installer: it stops HelioDash and keeps the data. A trial
version from before the service, installed for one user, is replaced, and its data
are copied; the originals stay in `%LOCALAPPDATA%\HelioDash` until you delete them.
The uninstaller, in the Windows settings under the installed apps, asks whether to
delete the data and keeps them by default. They are on one disk, so download a
[backup](PANEL.md#backup-and-restore) from time to time.

To build the installer yourself with Go, NSIS 3 and windres (`apt install nsis binutils-mingw-w64-x86-64`):

```bash
sh scripts/windows-installer.sh v0.20.0 "$(git rev-parse HEAD)"
```

## Upgrading from SolarGo

HelioDash was called SolarGo up to v0.5. An installation upgrades by changing
its image or binary only: its configuration, history, panel password, MQTT
topics and Home Assistant entities stay as they are. What it notices:

- the panel asks to sign in once more;
- the system device shows in Home Assistant as HelioDash System; its entity
  IDs, such as `sensor.solargo_system_pv_power`, stay;
- the log, the panel and the device info say HelioDash.

By way of installation:

- **`docker run`**: run the same command with the image
  `docker.io/gorbyo/heliodash`, the same container name, volume and device.
  `docker.io/gorbyo/solargo` got its last release with v0.7.0 and is no
  longer updated. `SOLARGO_CONFIG` and `SOLARGO_MQTT_BROKER` are still
  read; their new names are `HELIODASH_CONFIG` and `HELIODASH_MQTT_BROKER`.
- **compose** (`deploy/docker`): move the stack to the new names, see
  [below](#a-compose-stack-named-solargo).
- **Quadlet**: the installed `solargo*` units keep working; set
  `Image=docker.io/gorbyo/heliodash:latest` in `solargo.container`. Do not
  copy the new `heliodash*` units beside them: both publish the same ports.
  To move to the new names, stop `solargo.service`, move
  `~/.local/share/solargo` to `~/.local/share/heliodash` (and
  `solargo-homeassistant` to `heliodash-homeassistant`), remove the old unit
  files and install the new ones as in
  [DOCKER.md](DOCKER.md#podman-quadlet). The broker starts with an empty
  volume, see [below](#a-compose-stack-named-solargo).
- **binary and systemd**: the release archive holds `heliodash` and a
  `solargo` link to it. Put `heliodash` in place of `/opt/solargo/solargo`
  under either name; the unit and `/etc/solargo` can stay, since the unit
  passes `--config`.

### A compose stack named solargo

Up to v0.18 the compose files kept the former name in the project, the
service, the data directory and the variables. Stop the stack before updating
the files, then rename its data and settings:

```bash
cd deploy/docker
docker compose down
git pull
mv data/solargo data/heliodash
sed -i 's/^SOLARGO_/HELIODASH_/; s#gorbyo/solargo#gorbyo/heliodash#' .env
# only if you use a USB serial adapter; make your own changes to it again:
cp docker-compose.serial.yml docker-compose.override.yml
docker compose pull
docker compose up -d
```

Coming from v0.6 or older, also change the devices in
`data/heliodash/config.yaml` before `docker compose up -d`, or HelioDash does
not start: see [Upgrading from v0.6](PROFILES.md#upgrading-from-v06). If `.env`
names an image or a version of your own, set `HELIODASH_IMAGE` and
`HELIODASH_VERSION` as in `.env.example`.

If the files are already updated, stop the old stack with
`docker compose -p solargo down --remove-orphans`.

The broker starts with a new, empty volume. HelioDash publishes its discovery
and states again as it connects, so Home Assistant keeps its entities. To take
along what other devices left on the broker, copy the old volume before
`docker compose up -d`:

```bash
docker run --rm -v solargo_mosquitto-data:/from:ro \
  -v heliodash_mosquitto-data:/to \
  docker.io/library/eclipse-mosquitto:2 cp -a /from/. /to/
```

Compose then warns that it did not create the volume; that does no harm. Once
all works, `docker volume rm solargo_mosquitto-data` deletes the old one.
The Quadlet units use the same volume names.

## Coming from srne-inverter-to-mqtt

HelioDash grew out of [`srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) but does not read its configuration: rewrite it with `buses` and `devices` as described in [DEVICES.md](DEVICES.md#coming-from-srne-inverter-to-mqtt), and use the profile names `srne/asp`, `srne/asp_sh3` or `srne/hesp_sh3`. The binary, unit and install paths are new as well. Stop the old service before starting HelioDash, so they do not share the serial port, and finish any storm charge session first: HelioDash does not take over its recovery file.

```bash
sudo systemctl disable --now srne-inverter-to-mqtt.service
```
