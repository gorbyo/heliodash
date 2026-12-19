# Deployment

## Linux host

The service can run on a Linux machine connected to the inverter over local USB serial or through a serial-to-Ethernet converter. This page installs the release binary with systemd; to run SolarGo in a container with Docker Compose or Podman Quadlet, see [DOCKER.md](DOCKER.md).

Recommended:

- local Modbus RTU over `/dev/serial/by-path/...`, transparent RTU-over-TCP, or a Modbus TCP gateway,
- local systemd service,
- MQTT broker reachable over LAN or VPN,
- Home Assistant consuming MQTT Discovery remotely.

A small single-board computer is enough. SolarGo is verified on an Orange Pi
Zero 2W (Allwinner H618, 2 GB) running DietPi (Debian 13, arm64) with the
container image from Docker Hub, and runs a whole installation there: two
SRNE inverters, one through its USB port and one through a network gateway,
two BMSes through gateways and a Seplos BMS V3 group over the board's own
Bluetooth (see [DEVICES.md](DEVICES.md#bluetooth-on-the-hosts-own-adapter)).
It uses about 15 MB of memory and about 2% of one core, kept every minute of
the history over its first night (with the Seplos then read through an
ESPHome proxy), and came back by itself after a reboot.
A Solarman data logger works there too. The Armbian image for that board
did not boot on the unit tested; DietPi did at once.

MQTT is optional. With `mqtt.broker` empty SolarGo runs on its own: it polls
the devices, keeps the history, serves the web panel and runs storm charge,
and publishes nothing. The panel header shows MQTT as off, in grey. Set the
broker later, in the panel's Settings or the YAML file, to add Home
Assistant.

## Files

- binary: `/opt/solargo/solargo`
- config: `/etc/solargo/config.yaml`
- web panel password hash and session key: `/etc/solargo/auth.json`
- automatic storm-charge recovery state: `/etc/solargo/config.yaml.storm-charge-state.yaml`
- history database: `/etc/solargo/history.db` (see [HISTORY.md](HISTORY.md))
- configuration backups: `/etc/solargo/backups/`
- systemd unit: `/etc/systemd/system/solargo.service`

Each save from the web panel that changes something first copies the
current `config.yaml` to `backups/config-<UTC time>.yaml` next to it, readable
by its owner only, and keeps the newest 20. The service log lists what
changed, such as `configuration changed: buses[charger].port:
tcp://10.45.6.12:8002 -> tcp://10.45.6.12:8001`; passwords and keys show only
as "changed". To undo a save, stop the service, copy a backup over
`config.yaml` and start it again.

A ready-to-use unit file is included at [`deploy/systemd/solargo.service`](../deploy/systemd/solargo.service).

## Install

1. Create directories:

```bash
sudo mkdir -p /opt/solargo /etc/solargo
```

2. Copy the binary and example config:

```bash
sudo install -m 0755 solargo /opt/solargo/solargo
sudo install -m 0644 configs/config.example.yaml /etc/solargo/config.yaml
```

3. Edit the config:

- set the device `profile` to `asp`, `asp_sh3`, or `hesp_sh3`,
- set the bus `port` to the local serial port or a `tcp://host:port` endpoint,
- set the bus `network_protocol` to `rtu`, `rtu_over_tcp`, `modbus_tcp`, `solarman_v5` (a Solarman WiFi data logger, see [DEVICES.md](DEVICES.md#solarman-wifi-data-loggers)), `esphome_ble` (Bluetooth through an ESPHome proxy, see [DEVICES.md](DEVICES.md#bluetooth-through-an-esphome-proxy)), or `bluez_ble` (Bluetooth on the host's own adapter, see [DEVICES.md](DEVICES.md#bluetooth-on-the-hosts-own-adapter)),
- add further devices if needed, see [DEVICES.md](DEVICES.md),
- set MQTT broker credentials, or leave `mqtt.broker` empty to run without MQTT,
- set the listen address for the embedded panel.

4. Install the systemd unit:

```bash
sudo install -m 0644 deploy/systemd/solargo.service /etc/systemd/system/solargo.service
sudo systemctl daemon-reload
sudo systemctl enable --now solargo.service
```

5. Verify:

```bash
systemctl status solargo.service
curl http://127.0.0.1:8080/healthz
```

6. Open the web panel and set its password: the first visitor sets it. To
   reset a forgotten one:

```bash
sudo /opt/solargo/solargo password -config /etc/solargo/config.yaml
sudo systemctl restart solargo.service
```

## Notes

- Prefer `/dev/serial/by-path/...` or `/dev/serial/by-id/...` over `/dev/ttyUSB*`.
- For Ethernet converters, use `rtu_over_tcp` in transparent server mode or `modbus_tcp` when the converter performs Modbus TCP-to-RTU translation.
- If port `8080` is already occupied, change `http.listen` in the YAML config.
- The service publishes MQTT availability and Home Assistant Discovery automatically after connect.
- The storm-charge recovery file is created atomically with mode `0600` when a session starts. Keep it next to the config and do not edit it manually while the service is running.

## Coming from srne-inverter-to-mqtt

SolarGo grew out of [`srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) but does not read its configuration: rewrite it with `buses` and `devices` as described in [DEVICES.md](DEVICES.md#coming-from-srne-inverter-to-mqtt), and use the profile names `asp`, `asp_sh3` or `hesp_sh3`. The binary, unit and install paths are new as well. Stop the old service before starting SolarGo, so they do not share the serial port, and finish any storm charge session first: SolarGo does not take over its recovery file.

```bash
sudo systemctl disable --now srne-inverter-to-mqtt.service
```
