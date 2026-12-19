# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.6.0, the name HelioDash

v0.5.0 is described in the changelog.

SolarGo, the former name, is also that of GoodWe's app for its inverters, so the project
becomes HelioDash, the name its site already uses. A running installation
upgrades by changing its image or binary only: its config, volume, MQTT
topics, Home Assistant entities and history keep working, the old image
name, binary name and environment variables are still accepted, and
signed-in users sign in once more. The design is in
[docs/design/rename-heliodash.md](docs/design/rename-heliodash.md).

## v0.7.0, every device in YAML

Describe SRNE inverters by YAML profiles, like the BMSes and meters, and
remove the Go driver: one engine for every device, and a new inverter family
without new code. What the SRNE driver does in code becomes vendor-neutral
blocks that a profile switches on: profiles that extend others, the unlock
before writes, rules between settings, clock control, computed points and
managed grid charging. No expression language in profiles. Every device
speaks Modbus, so the notion of a driver goes: a device selects only a
profile, and a configuration that still names a driver is refused with the
replacement in the message. The design is in
[docs/design/profile-schema-2.md](docs/design/profile-schema-2.md).

## Hardware verification

Profiles that are written from the vendor documents but not yet checked on a
device:

- `seplos_bms_v3` on a single pack (the parallel group profile is verified),
- `eastron_sdm120` meter,
- `asp_sh3` additions made on single-phase units, which need a three-phase
  unit to confirm.

## Quality

- Tests for `cmd/*` and `internal/serialdetect`.
- Checks of the web panel beyond syntax, such as that every interface string
  has a Ukrainian translation.

## Ideas

Not planned yet; open an issue to discuss.

- Restore of a configuration backup from the panel, and backup and restore
  of the history. Saves from the panel already back up `config.yaml`.
- Home Assistant entity names in a chosen language, with entity IDs kept in
  English.
- CSV export of the history.
- Alerts through MQTT and Home Assistant: low state of charge, grid loss,
  device offline.
- An API token for scripts, next to the panel password.
- More hardware families through new drivers or Modbus profiles.
