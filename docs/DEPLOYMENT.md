# Deployment

## Linux host

The service can run on a Linux machine connected to the inverter over local USB serial or through a serial-to-Ethernet converter.

Recommended:

- local Modbus RTU over `/dev/serial/by-path/...`, transparent RTU-over-TCP, or a Modbus TCP gateway,
- local systemd service,
- MQTT broker reachable over LAN or VPN,
- Home Assistant consuming MQTT Discovery remotely.

## Files

- binary: `/opt/solargo/solargo`
- config: `/etc/solargo/config.yaml`
- automatic storm-charge recovery state: `/etc/solargo/config.yaml.storm-charge-state.yaml`
- history database: `/etc/solargo/history.db` (see [HISTORY.md](HISTORY.md))
- systemd unit: `/etc/systemd/system/solargo.service`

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

- set the device `profile` to `asp`, `spi_h3p`, or `hesp_sh3`,
- set the bus `port` to the local serial port or a `tcp://host:port` endpoint,
- set the bus `network_protocol` to `rtu`, `rtu_over_tcp`, `modbus_tcp`, or `esphome_ble` (Bluetooth through an ESPHome proxy, see [DEVICES.md](DEVICES.md#bluetooth-through-an-esphome-proxy)),
- add further devices if needed, see [DEVICES.md](DEVICES.md),
- set MQTT broker credentials,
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

## Notes

- Prefer `/dev/serial/by-path/...` or `/dev/serial/by-id/...` over `/dev/ttyUSB*`.
- For Ethernet converters, use `rtu_over_tcp` in transparent server mode or `modbus_tcp` when the converter performs Modbus TCP-to-RTU translation.
- If port `8080` is already occupied, change `http.listen` in the YAML config.
- The service publishes MQTT availability and Home Assistant Discovery automatically after connect.
- The storm-charge recovery file is created atomically with mode `0600` when a session starts. Keep it next to the config and do not edit it manually while the service is running.

## Migrating from srne-inverter-to-mqtt

The binary, unit and install paths were renamed. The config format and MQTT topics are unchanged.

```bash
sudo systemctl disable --now srne-inverter-to-mqtt.service
sudo mkdir -p /opt/solargo /etc/solargo
sudo cp -a /etc/srne-inverter-to-mqtt/. /etc/solargo/
```

Then install the new binary and unit as described above. The storm-charge recovery file moves with the config, so make sure no storm charge session is active while you migrate.
