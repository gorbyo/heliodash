# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.4.0

v0.3.0, the first release of SolarGo as a project of its own, is described in
the changelog. The items planned for v0.4.0 (the Solarman V5 transport,
running without MQTT and the SolarGo System device in Home Assistant) are
done and listed under Unreleased in the changelog; it can take more from the
lists below.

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

- Backup and restore of the configuration and the history.
- CSV export of the history.
- Alerts through MQTT and Home Assistant: low state of charge, grid loss,
  device offline.
- An API token for scripts, next to the panel password.
- More hardware families through new drivers or Modbus profiles.
