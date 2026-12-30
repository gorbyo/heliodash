# HelioDash

**Self-hosted monitoring and control for a solar station.** HelioDash reads
inverters, battery BMSes and energy meters, combines them into one view of the
station and keeps the history. It has a web panel of its own, in English and
Ukrainian, and works with Home Assistant through MQTT. No cloud, no account.

![The web panel: energy flow, planned outages, today's totals and the battery groups](https://raw.githubusercontent.com/gorbyo/heliodash/main/docs/screenshots/web-panel-live.png)

- **Connections:** USB RS485 adapters, serial to Ethernet gateways, Modbus
  TCP, Solarman WiFi data loggers, Bluetooth
- **Devices:** SRNE inverters, RFN (GSL Energy) and Seplos batteries verified
  on hardware; Deye inverters read only, the single-phase ones checked in part; any other Modbus
  device with a YAML profile, which the panel can add
- **Outages:** the planned ones on the panel, grid charging at night or before
  an outage on SRNE inverters, notifications in Telegram, ntfy, Gotify or a
  webhook
- **Safe to try:** a new installation only reads; writing to the inverter is
  turned on separately

Website: https://heliodash.org

Source, documentation and issues: https://github.com/gorbyo/heliodash

## Tags

| Tag | What it is |
|---|---|
| `latest` | the newest release |
| `X.Y`, such as `0.19` | the newest release of that version, fixes included |
| `X.Y.Z`, such as `0.19.0` | that exact release |

Images are built for `linux/amd64` and `linux/arm64` (a PC, a mini PC, a
Raspberry Pi 4 or 5 with a 64-bit OS). `linux/arm64` is verified on an
Orange Pi Zero 2W running DietPi. The same images are published as
`ghcr.io/gorbyo/heliodash`.

## Run

With a USB RS485 adapter:

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 \
  -e TZ=Europe/Kyiv \
  -v heliodash-data:/data \
  --device /dev/serial/by-id/usb-XXXX:/dev/ttyUSB0 \
  gorbyo/heliodash:latest
```

Leave out `--device` for a serial to Ethernet gateway or a Solarman data
logger. Then open `http://<host>:8080` right away: the first visitor sets the
panel's password. The bus, the devices and the MQTT broker are set in
Settings; without a broker HelioDash runs without MQTT. The panel serves plain
HTTP, so publish the port only on a trusted network.

`/data` holds `config.yaml`, created on the first start, the panel password,
the history database and the configuration backups. Keep it on a volume.

### Docker Compose

```yaml
services:
  heliodash:
    image: gorbyo/heliodash:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      TZ: Europe/Kyiv
    volumes:
      - ./data:/data:Z
    # only for a USB adapter:
    # devices:
    #   - /dev/serial/by-id/usb-XXXX:/dev/ttyUSB0
```

A stack with a Mosquitto broker and Home Assistant, and Podman Quadlet units,
are in the repository:
[docs/DOCKER.md](https://github.com/gorbyo/heliodash/blob/main/docs/DOCKER.md).
Home Assistant OS can run HelioDash as an
[add-on](https://github.com/gorbyo/heliodash-ha-addon) instead.

## Update

```bash
docker pull gorbyo/heliodash:latest
docker rm -f heliodash
# then the same docker run as above
```

With Compose: `docker compose pull && docker compose up -d`. The configuration
and the history stay in `/data`. What changed is in the
[changelog](https://github.com/gorbyo/heliodash/blob/main/CHANGELOG.md).

HelioDash was called SolarGo up to v0.5, and the former image
`gorbyo/solargo` is no longer updated: see
[Upgrading from SolarGo](https://github.com/gorbyo/heliodash/blob/main/docs/DEPLOYMENT.md#upgrading-from-solargo).

## License

`AGPL-3.0-only` ([LICENSE](https://github.com/gorbyo/heliodash/blob/main/LICENSE)).
HelioDash derives from
[SPDG/srne-inverter-to-mqtt](https://github.com/SPDG/srne-inverter-to-mqtt)
by Tomasz Skręt (Apache-2.0); see [NOTICE](https://github.com/gorbyo/heliodash/blob/main/NOTICE)
and [TRADEMARK.md](https://github.com/gorbyo/heliodash/blob/main/TRADEMARK.md).
