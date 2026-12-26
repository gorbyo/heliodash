# Design: rename SolarGo to HelioDash

Status: draft for review. Target: v0.6.0, its own release, before profile schema 2 (v0.7.0).

## Why

SolarGo is the name of GoodWe's app that configures GoodWe inverters over
Wi-Fi and Bluetooth: the same field, and the first result for "SolarGo
inverter". Users will confuse the two, and the name may be a registered
trademark. HelioDash has no product of that name in the field; the site and
the domains heliodash.org and heliodash.dev already use it. The one other
use found is `mgjeon/heliodash`, a heliosphere data tool that also holds
`heliodash` on PyPI, which this project does not need.

Before the first step: look the name up in the WIPO Global Brand Database and
EUIPO, classes 9 and 42.

## Rule: nothing that runs today breaks

A running installation upgrades by changing the image or binary only. Its
config, volume, unit file, MQTT topics, Home Assistant entities and history
keep working without an edit. Everything old is accepted through at least
the next minor release and named in the changelog with its replacement.

## What changes, and how existing installations keep working

### Code and build

| Item | Today | After | Compatibility |
|---|---|---|---|
| GitHub repository | `gorbyo/solargo` | `gorbyo/heliodash` | GitHub redirects web, git and API URLs. Pages keeps heliodash.org. |
| Go module | `github.com/gorbyo/solargo` | `github.com/gorbyo/heliodash` | Nothing imports it from outside. |
| Command | `cmd/solargo`, binary `solargo` | `cmd/heliodash`, binary `heliodash` | The image also has `/usr/local/bin/solargo` as a link; release archives carry both names for one minor release. |
| Release archives | `solargo_vX_linux_ARCH.tar.gz` | `heliodash_vX_linux_ARCH.tar.gz` | Old archives stay on old releases. |
| Text in logs, panel, errors, usage | SolarGo | HelioDash | None needed. |
| ESPHome client info | `SolarGo <host>` | `HelioDash <host>` | None needed. |

### Images

| Item | Today | After |
|---|---|---|
| Docker Hub | `docker.io/gorbyo/solargo` | `docker.io/gorbyo/heliodash`; the same image was pushed to `gorbyo/solargo` up to v0.7.0 |
| GHCR | `ghcr.io/gorbyo/solargo` | `ghcr.io/gorbyo/heliodash`; `ghcr.io/gorbyo/solargo` up to v0.7.0 |

Docker Hub repositories cannot be renamed. `gorbyo/solargo` gets the same
tags through the transition, and its description points to the new name.
When it stops, its last tag is announced in the changelog.

### Environment and paths

| Item | Today | After | Compatibility |
|---|---|---|---|
| Entrypoint variables | `SOLARGO_CONFIG`, `SOLARGO_MQTT_BROKER` | `HELIODASH_CONFIG`, `HELIODASH_MQTT_BROKER` | The old names are read when the new ones are unset. |
| Compose variables | `SOLARGO_IMAGE`, `SOLARGO_VERSION`, `SOLARGO_HTTP_*`, `SOLARGO_SERIAL_DEVICE` | unchanged up to v0.18, `HELIODASH_*` from v0.19 | podman-compose 1.5 does not expand a nested default such as `${A:-${B:-x}}`, so the files cannot read both names; a renamed variable would silently drop a user's `.env` setting. |
| Image config template | `/usr/share/solargo/config.yaml` | `/usr/share/heliodash/config.yaml` | Used only on a first start. |
| Container data | `/data` | `/data` | Unchanged. |
| Volume names in docs | `solargo-data` | `heliodash-data` for new installations | A user's volume keeps its name: docs say so. |
| Compose project, service, data directory | `name: solargo`, service `solargo`, `data/solargo` | unchanged up to v0.18, `heliodash` from v0.19 by a [manual move](../DEPLOYMENT.md#a-compose-stack-named-solargo) | A new project or service name would start a second stack beside the running one, with an empty data directory and a port clash. |
| systemd and Quadlet units | `solargo.service`, `solargo.container`, `/opt/solargo`, `/etc/solargo` | `heliodash.*`, `/opt/heliodash`, `/etc/heliodash` for new installations | Existing units keep their paths; `--config` is always explicit. |

### MQTT and Home Assistant

These carry the user's data, so most stay as they are.

| Item | Today | After | Why |
|---|---|---|---|
| Default `mqtt.topic_prefix` | `solargo` | `solargo`, unchanged | A config without the key would move every topic and every HA entity. New example configs set `heliodash` explicitly. |
| Default `mqtt.client_id` | `solargo` | `heliodash` | Only the broker sees it; existing configs set it explicitly. |
| System device `identifiers`, `unique_id` prefix | `solargo_system` | unchanged | HA keys the device, its entities and their history on these. |
| System device name, manufacturer | `SolarGo System`, `SolarGo` | `HelioDash System`, `HelioDash` | HA shows the new name; entity IDs already made stay. |
| System entity IDs | `sensor.solargo_system_*`, derived by HA from the name | discovery sets `object_id` and `default_entity_id: sensor.solargo_system_*` | Without it a new installation would get `sensor.heliodash_system_*` and the panel's dashboard YAML, which writes `sensor.solargo_system_*`, would not match. Keeping one ID for every installation is simpler than detecting which one HA chose. |
| (check) | `default_entity_id` replaced `object_id` in HA MQTT discovery in 2025.10 | confirm against the HA version users run before relying on it | |
| Discovery `origin`/`sw` name | SolarGo | HelioDash | Shown only. |

### Panel

| Item | Today | After | Compatibility |
|---|---|---|---|
| Session cookie | `solargo_session` | `heliodash_session` | Signed-in users sign in once more; said in the changelog. |
| Session signature prefix | `solargo-session:` | unchanged | Internal; changing it buys nothing. |
| localStorage keys | `solargo*` | `heliodash*` | Read the old key once when the new one is missing. |
| JS globals and events | `SolarGoI18n`, `solargo:tab`, ... | `HelioDash...` | Internal. |
| Dashboard YAML view path | `solargo-system` | unchanged | Users have pasted it into HA. |

## Order of work

1. Trademark lookup. Stop here if the name is taken in classes 9/42.
2. One commit renames code, module, command, texts, workflows and deploy
   files, with the compatibility listed above and tests for: old environment
   variables, the `solargo` link in the image, unchanged MQTT topics and
   unique IDs, `default_entity_id`.
3. Image workflow pushes to both repositories on Docker Hub and GHCR. Create
   `gorbyo/heliodash` on Docker Hub first.
4. Docs, READMEs, site and `CHANGELOG` ("HelioDash, formerly SolarGo"), with a
   short "Upgrading from SolarGo" section in DEPLOYMENT.md.
5. Rename the GitHub repository; update the git remote and Pages check.
6. Release. Verify on the dev instance and prod with an unchanged config:
   same topics, same HA entities, history continues, one re-login.
7. Move the dev Quadlet and the Orange Pi to `gorbyo/heliodash`; their
   volumes keep their names.
8. Forum posts: a short note under the existing threads.

## Not in this change

- Changing a running user's topic prefix or entity IDs: they are user data.
- Removing `gorbyo/solargo` images, the binary link or the old variables:
  announced later, at least one minor release after the rename.
