# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.7.0, every device in YAML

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

## After v0.7.0: storm charge on a schedule

Planned, without a release number yet. Storm charge already charges the
battery from the grid to a target state of charge and restores the settings
afterwards; what is missing is starting it by itself. Both items below add a
trigger and reuse the same session, with its limits, timeout and rollback.

- **Outage schedules.** Read the planned power outage schedule for the
  user's queue (YASNO, DTEK and the regional utilities in Ukraine), show the
  next outage in the panel and in Home Assistant, and start a storm charge
  far enough ahead of it to reach the target in time. A source is a small
  provider that can be switched off; without internet access HelioDash keeps
  working with the last schedule fetched, and a manual session still works.
- **Night tariff.** A two-zone tariff, day and night, with the price of each
  zone, and the cost of the energy taken from the grid per day and month from
  the history. Night charging is a storm charge in the night zone, started
  late enough to finish by its end, with the target raised to 100% when the
  schedule shows an outage in the next 24 hours.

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
