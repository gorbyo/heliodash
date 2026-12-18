# Docker all-in-one stack

[`deploy/docker`](../deploy/docker) runs SolarGo together with a Mosquitto
broker and, optionally, Home Assistant:

| Service | Image | Port |
|---|---|---|
| `solargo` | built from this repository | `127.0.0.1:8080` |
| `mosquitto` | `eclipse-mosquitto:2` | `127.0.0.1:1883` |
| `homeassistant` (profile `homeassistant`) | `home-assistant:stable` | `8123` |

## Start

Run these on the machine the inverter's serial adapter is plugged into:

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
- `TZ`: your time zone.

Then start the stack:

```bash
mkdir -p data/solargo data/homeassistant
docker compose up -d --build
docker compose logs -f solargo
```

## Configure SolarGo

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

## Connect Home Assistant

1. Open `http://<host>:8123` and create the owner account.
2. Go to Settings, Devices & services, Add integration, MQTT.
3. Set the broker to `mosquitto` and the port to `1883`, without a user name.

Each configured device shows up under its name, with sensors and
controls created through MQTT Discovery. If Home Assistant runs elsewhere,
point its MQTT integration at this host and set `MQTT_BIND=0.0.0.0` in `.env`,
after adding authentication to `mosquitto.conf`.

## Serial-to-Ethernet gateway

Skip `docker-compose.override.yml`. Set the bus `port` to
`tcp://<gateway>:<port>` and its `network_protocol` to `rtu_over_tcp` or
`modbus_tcp` in the web panel's Settings view.

## Podman

`podman compose` (with the `podman-compose` provider) works with the same
files and was used to test this stack. Differences:

- `data/solargo` and `data/homeassistant` must exist before the first start;
- `COMPOSE_PROFILES` is read from `.env`, but `COMPOSE_FILE` is not, which is
  why the adapter goes into `docker-compose.override.yml`;
- rootless Podman opens the serial adapter with your user's permissions. Your
  user needs access to the device (on most distributions, membership of the
  `dialout` group), and `docker-compose.override.yml` needs the commented
  `group_add: [keep-groups]` lines enabled.

## Podman Quadlet

`deploy/quadlet` holds the same stack as systemd units for Podman 5 or later.
They are written for rootless Podman and expect the repository at
`~/solargo`; edit the paths in `solargo.build` and
`solargo-mosquitto.container` if it is elsewhere. The data lives outside the
checkout, in `~/.local/share/solargo` (`config.yaml`, `history.db`, the storm
charge recovery file, the configuration backups in `backups/`) and `~/.local/share/solargo-homeassistant`, so
`git clean` or a fresh clone leaves it alone. Ports, `TZ` and the serial
adapter (`AddDevice=`, `GroupAdd=`) are set in the `.container` files, not in
`.env`.

```bash
mkdir -p ~/.local/share/solargo ~/.local/share/solargo-homeassistant
mkdir -p ~/.config/containers/systemd
cp ~/solargo/deploy/quadlet/* ~/.config/containers/systemd/
# leave out solargo-homeassistant.container if Home Assistant runs elsewhere
systemctl --user daemon-reload
systemctl --user start solargo.service   # builds the image, starts the broker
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
carry over without a move. After `git pull`,
`systemctl --user restart solargo-build.service solargo.service` rebuilds the
image and recreates the container.

## Stop

```bash
docker compose down        # keeps data/ and the broker volume
docker compose down -v     # also deletes the broker's retained messages
```

## Update

```bash
git pull
docker compose up -d --build
```

`podman-compose` rebuilds the image but keeps the running container; add
`--force-recreate` so that SolarGo starts from the new image:

```bash
podman-compose up -d --build --force-recreate solargo
```

`data/` keeps the SolarGo config, the storm charge recovery file and the
Home Assistant configuration; the broker keeps retained messages in the
`mosquitto-data` volume.
