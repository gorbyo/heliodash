# SolarGo

Monitoring and control of a solar power station: SolarGo reads inverters,
battery BMSes and energy meters over Modbus (USB RS485 adapters, serial to
Ethernet gateways, Solarman WiFi data loggers, Bluetooth through an ESPHome
proxy), publishes them to Home Assistant through MQTT discovery and has a web
panel of its own with live data, history and inverter settings.

Source, documentation and issues: https://github.com/gorbyo/solargo

## Tags

| Tag | What it is |
|---|---|
| `latest` | the newest release |
| `0.4` | the newest release of 0.4, fixes included |
| `0.4.0` | that exact release |

Images are built for `linux/amd64` and `linux/arm64` (a PC, a mini PC, a
Raspberry Pi 4 or 5 with a 64-bit OS). `linux/arm64` is verified on an
Orange Pi Zero 2W running DietPi. The same images are published as
`ghcr.io/gorbyo/solargo`.

## Run

With a USB RS485 adapter and Home Assistant's MQTT broker elsewhere:

```bash
docker run -d --name solargo --restart unless-stopped \
  -p 8080:8080 \
  -e TZ=Europe/Kyiv \
  -v solargo-data:/data \
  --device /dev/serial/by-id/usb-XXXX:/dev/ttyUSB0 \
  gorbyo/solargo:latest
```

Leave out `--device` for a serial to Ethernet gateway or a Solarman data
logger. Then open `http://<host>:8080`: the first visit sets the panel's
password, and Settings sets the bus, the devices and the MQTT broker, or
leaves the broker empty to run without MQTT;
`-e SOLARGO_MQTT_BROKER=tcp://<broker>:1883` sets it on the first start. The panel serves plain HTTP;
publish the port only on a trusted network.

`/data` holds `config.yaml`, created on the first start, the panel password,
the history database and the configuration backups. Keep it on a volume.

For SolarGo together with a Mosquitto broker and Home Assistant, use the
Docker Compose stack or the Podman Quadlet units in the repository:
https://github.com/gorbyo/solargo/blob/main/docs/DOCKER.md

## Update

```bash
docker pull gorbyo/solargo:latest
docker rm -f solargo
# then the same docker run as above
```

The configuration and the history stay in `/data`.

## License

Apache-2.0. SolarGo derives from
[SPDG/srne-inverter-to-mqtt](https://github.com/SPDG/srne-inverter-to-mqtt)
by Tomasz Skręt.
