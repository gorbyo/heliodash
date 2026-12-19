# Containers

SolarGo is published as a container image for `linux/amd64` and
`linux/arm64`, as `docker.io/gorbyo/solargo` and the same as
`ghcr.io/gorbyo/solargo`. `linux/arm64` is verified on an Orange Pi Zero 2W
running DietPi, see [DEPLOYMENT.md](DEPLOYMENT.md#linux-host):

| Tag | What it is |
|---|---|
| `latest` | the newest release |
| `0.5` | the newest release of 0.5, fixes included |
| `0.5.0` | that exact release |

## A single container

When the MQTT broker and Home Assistant already run elsewhere, or SolarGo runs
without MQTT, one container is enough:

```bash
docker run -d --name solargo --restart unless-stopped \
  -p 8080:8080 \
  -e TZ=Europe/Kyiv \
  -v solargo-data:/data \
  --device /dev/serial/by-id/usb-XXXX:/dev/ttyUSB0 \
  docker.io/gorbyo/solargo:latest
```

Leave out `--device` for a serial-to-Ethernet gateway or a Solarman data
logger. `/data` holds the configuration, created on the first start, the
panel password, the history and the configuration backups. Open
`http://<host>:8080`, set the panel's password and, in Settings, the bus,
the devices and, for Home Assistant, the MQTT broker; left empty, SolarGo
runs without MQTT. `-e SOLARGO_MQTT_BROKER=tcp://<broker>:1883` sets the
broker on the first start instead.

To update, pull the image and create the container again with the same
command; the data stays in the volume:

```bash
docker pull docker.io/gorbyo/solargo:latest
docker rm -f solargo
```

## All-in-one stack

[`deploy/docker`](../deploy/docker) runs SolarGo together with a Mosquitto
broker and, optionally, Home Assistant:

| Service | Image | Port |
|---|---|---|
| `solargo` | `docker.io/gorbyo/solargo:latest` | `127.0.0.1:8080` |
| `mosquitto` | `eclipse-mosquitto:2` | `127.0.0.1:1883` |
| `homeassistant` (profile `homeassistant`) | `home-assistant:stable` | `8123` |

### Start

Run these on the machine the inverter's serial adapter is plugged into, in a
clone of the repository or a copy of its `deploy/docker` directory:

```bash
cd deploy/docker
cp .env.example .env
# only for a USB serial adapter, not for a serial-to-Ethernet gateway:
cp docker-compose.serial.yml docker-compose.override.yml
```

`docker-compose.yml` itself needs no hardware. The USB adapter is passed in by
`docker-compose.override.yml`, which both `docker compose` and `podman compose`
merge automatically.

Edit `.env`:

- `SOLARGO_SERIAL_DEVICE`: the adapter, preferably a stable path from
  `ls -l /dev/serial/by-id/`;
- `COMPOSE_PROFILES`: keep `homeassistant` to start Home Assistant too, or
  leave it empty if Home Assistant already runs elsewhere;
- `SOLARGO_HTTP_BIND`: `127.0.0.1` keeps the web panel local; set `0.0.0.0` to
  open it from other machines (it asks for a password, set on the first
  visit, but serves plain HTTP);
- `TZ`: your time zone, which is also the one SolarGo sets the inverter
  clock to;
- `SOLARGO_VERSION`: `latest`, or a version such as `0.4` to stay on it.

Then start the stack:

```bash
mkdir -p data/solargo data/homeassistant
docker compose up -d
docker compose logs -f solargo
```

### Configure SolarGo

On first start SolarGo writes `data/solargo/config.yaml` from
[`deploy/docker/config.yaml`](../deploy/docker/config.yaml). Open the web
panel at `http://<host>:8080`, go to Settings and set at least:

- the driver and profile: for SRNE, `asp`, `asp_sh3` or `hesp_sh3`;
  for another Modbus device, the `modbus` driver and a
  [profile](PROFILES.md). Put your own profiles in `data/solargo/profiles`;
- the slave ID and bus settings, if they differ from 9600 8N1, slave 1;
- further devices, such as a meter on the same RS485 line, under Devices
  (see [DEVICES.md](DEVICES.md)).

Inside the container the adapter is always `/dev/ttyUSB0`, whatever its host
path. Keep the bus `port` at that value. The panel saves to
`data/solargo/config.yaml` and the change takes effect without a restart.
Keep `http.listen` at `0.0.0.0:8080`, or the panel and the health check
become unreachable.

### Connect Home Assistant

1. Open `http://<host>:8123` and create the owner account.
2. Go to Settings, Devices & services, Add integration, MQTT.
3. Set the broker to `mosquitto` and the port to `1883`, without a user name.

Each configured device shows up under its name, with sensors and
controls created through MQTT Discovery. If Home Assistant runs elsewhere,
point its MQTT integration at this host and set `MQTT_BIND=0.0.0.0` in `.env`,
after adding authentication to `mosquitto.conf`.

### Serial-to-Ethernet gateway

Skip `docker-compose.override.yml`. Set the bus `port` to
`tcp://<gateway>:<port>` and its `network_protocol` to `rtu_over_tcp` or
`modbus_tcp` in the web panel's Settings view.

### Bluetooth

A bus with `network_protocol: bluez_ble` (see
[DEVICES.md](DEVICES.md#bluetooth-on-the-hosts-own-adapter)) reaches the
host's BlueZ through the system D-Bus. Give the container the bus socket and
nothing else:

```bash
docker run ... -v /run/dbus:/run/dbus:ro ...
```

In a compose file add `- /run/dbus:/run/dbus:ro` to the SolarGo service's
`volumes`; in a Quadlet `.container` file add
`Volume=/run/dbus:/run/dbus:ro`. BlueZ's D-Bus policy decides who may use
Bluetooth: root may, so a Docker container works as it is. Rootless Podman
connects as the user who runs it; if BlueZ refuses it, that user needs the
access the policy in `/usr/share/dbus-1/system.d/bluetooth.conf` grants,
which on Debian is membership of the `bluetooth` group.

### Podman

`podman compose` (with the `podman-compose` provider) works with the same
files and was used to test this stack. Differences:

- `data/solargo` and `data/homeassistant` must exist before the first start;
- `COMPOSE_PROFILES` is read from `.env`, but `COMPOSE_FILE` is not, which is
  why the adapter goes into `docker-compose.override.yml`;
- rootless Podman opens the serial adapter with your user's permissions. Your
  user needs access to the device (on most distributions, membership of the
  `dialout` group), and `docker-compose.override.yml` needs the commented
  `group_add: [keep-groups]` lines enabled.

### Stop

```bash
docker compose down        # keeps data/ and the broker volume
docker compose down -v     # also deletes the broker's retained messages
```

### Update

```bash
docker compose pull
docker compose up -d
```

`podman-compose` keeps the running container; add `--force-recreate` so that
SolarGo starts from the new image:

```bash
podman-compose pull
podman-compose up -d --force-recreate solargo
```

### Build from source

To run your own changes, build the image from the checkout with
`docker-compose.build.yml`. Name the files explicitly, the adapter's last if
you use one:

```bash
docker compose -f docker-compose.yml -f docker-compose.build.yml \
  -f docker-compose.override.yml up -d --build
```

`data/` keeps the SolarGo config, the storm charge recovery file and the
Home Assistant configuration; the broker keeps retained messages in the
`mosquitto-data` volume.

## Podman Quadlet

`deploy/quadlet` holds the same stack as systemd units for Podman 5 or later.
They are written for rootless Podman and run the published image
`docker.io/gorbyo/solargo:latest`. The broker's `mosquitto.conf` comes from
the repository, expected at `~/solargo`; edit its path in
`solargo-mosquitto.container` if it is elsewhere. The data lives outside the
checkout, in `~/.local/share/solargo` (`config.yaml`, `history.db`, the storm
charge recovery file, the configuration backups in `backups/`) and
`~/.local/share/solargo-homeassistant`, so `git clean` or a fresh clone
leaves it alone. Ports, `TZ` and the serial
adapter (`AddDevice=`, `GroupAdd=`) are set in the `.container` files, not in
`.env`.

```bash
mkdir -p ~/.local/share/solargo ~/.local/share/solargo-homeassistant
mkdir -p ~/.config/containers/systemd
cp ~/solargo/deploy/quadlet/* ~/.config/containers/systemd/
# leave out solargo-homeassistant.container if Home Assistant runs elsewhere
systemctl --user daemon-reload
systemctl --user start solargo.service   # pulls the image, starts the broker
loginctl enable-linger "$USER"           # start at boot without a login
```

Stop a compose stack first (`podman-compose down`): both publish the same
ports. To keep the configuration and history of a compose setup, move its data
directories before the first start, instead of the `mkdir` above (moving the
directory whole keeps hidden files such as Home Assistant's `.storage`):

```bash
mkdir -p ~/.local/share
mv ~/solargo/deploy/docker/data/solargo ~/.local/share/solargo
mv ~/solargo/deploy/docker/data/homeassistant ~/.local/share/solargo-homeassistant
```

The broker reuses the `solargo_mosquitto-data` volume, so retained messages
carry over without a move.

`solargo.container` has `AutoUpdate=registry`: `podman auto-update` pulls a
newer image and restarts SolarGo, and `systemctl --user enable --now
podman-auto-update.timer` does that every day. To pin a version, set the tag
in `Image=`, such as `docker.io/gorbyo/solargo:0.5`.

To build from the repository instead, set `Image=solargo.build` in
`solargo.container` (and the repository path in `solargo.build`, if it is not
at `~/solargo`). Then, after `git pull`,
`systemctl --user restart solargo-build.service solargo.service` rebuilds the
image and recreates the container.
