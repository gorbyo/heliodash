# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.5.0

v0.4.2 is described in the changelog. Planned for v0.5.0:

- Log when a bus cannot be opened or a device stops answering, and when it
  answers again. Today only the panel shows it, so `docker logs` of a first
  start with a missing adapter says nothing.
- A stronger guard on Reset Machine in the web panel than a confirmation
  dialog, against an accidental press.
- Answer slower links quickly: the SRNE unlock before a write gets no reply
  through some gateways and costs a full timeout, 3 s on each write.
- Bluetooth on the host's own adapter, so one small board reads a BMS over
  BLE as well as inverters over USB and the network, without an ESPHome
  proxy beside it. An Orange Pi Zero 2W already runs a whole installation
  (two SRNE inverters, one over its own USB port, and three BMS) with no
  gaps in the history, but its Seplos BMS still goes through the proxy.
  First check the Orange Pi Zero 2W's onboard Bluetooth
  (UWE5622, `hci0` under DietPi) with the Seplos BMS V3 that the proxy reads
  today: range, a steady connection and reconnects. Then a bus transport
  over BlueZ, with the same Modbus RTU over BLE framing and the
  `ble_address` and UUID settings of `esphome_ble`, and what the container
  needs for it (the D-Bus socket or host networking) in the Docker and
  Quadlet docs.

It can take more from the lists below.

## v0.6.0: every device in YAML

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
