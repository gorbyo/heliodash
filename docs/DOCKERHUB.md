# HelioDash

Formerly SolarGo. The image is `docker.io/gorbyo/heliodash`. The former
`docker.io/gorbyo/solargo` got its last release with 0.7.0 and is no longer
updated: switch an installation that pulls it to `gorbyo/heliodash`. See
[Upgrading from SolarGo](https://github.com/gorbyo/heliodash/blob/main/docs/DEPLOYMENT.md#upgrading-from-solargo).

Monitoring and control of a solar power station: HelioDash reads inverters,
battery BMSes and energy meters over Modbus (USB RS485 adapters, serial to
Ethernet gateways, Solarman WiFi data loggers, Bluetooth through an ESPHome
proxy), publishes them to Home Assistant through MQTT discovery and has a web
panel of its own with live data, history and inverter settings.

Source, documentation and issues: https://github.com/gorbyo/heliodash

## Tags

| Tag | What it is |
|---|---|
| `latest` | the newest release |
| `0.7` | the newest release of 0.7, fixes included |
| `0.7.0` | that exact release |

Images are built for `linux/amd64` and `linux/arm64` (a PC, a mini PC, a
Raspberry Pi 4 or 5 with a 64-bit OS). `linux/arm64` is verified on an
Orange Pi Zero 2W running DietPi. The same images are published as
`ghcr.io/gorbyo/heliodash`.

## Run

With a USB RS485 adapter and Home Assistant's MQTT broker elsewhere:

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 \
  -e TZ=Europe/Kyiv \
  -v heliodash-data:/data \
  --device /dev/serial/by-id/usb-XXXX:/dev/ttyUSB0 \
  gorbyo/heliodash:latest
```

Leave out `--device` for a serial to Ethernet gateway or a Solarman data
logger. Then open `http://<host>:8080`: the first visit sets the panel's
password, and Settings sets the bus, the devices and the MQTT broker, or
leaves the broker empty to run without MQTT;
`-e HELIODASH_MQTT_BROKER=tcp://<broker>:1883` sets it on the first start. The panel serves plain HTTP;
publish the port only on a trusted network.

`/data` holds `config.yaml`, created on the first start, the panel password,
the history database and the configuration backups. Keep it on a volume.

For HelioDash together with a Mosquitto broker and Home Assistant, use the
Docker Compose stack or the Podman Quadlet units in the repository:
https://github.com/gorbyo/heliodash/blob/main/docs/DOCKER.md

## Update

```bash
docker pull gorbyo/heliodash:latest
docker rm -f heliodash
# then the same docker run as above
```

The configuration and the history stay in `/data`.

## License

Dual-licensed under `AGPL-3.0-only` ([LICENSE](https://github.com/gorbyo/heliodash/blob/main/LICENSE))
and a separate commercial license ([COMMERCIAL.md](https://github.com/gorbyo/heliodash/blob/main/COMMERCIAL.md)).
HelioDash derives from
[SPDG/srne-inverter-to-mqtt](https://github.com/SPDG/srne-inverter-to-mqtt)
by Tomasz Skręt (Apache-2.0); see [NOTICE](https://github.com/gorbyo/heliodash/blob/main/NOTICE)
and [TRADEMARK.md](https://github.com/gorbyo/heliodash/blob/main/TRADEMARK.md).
