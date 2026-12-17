# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.4.0

v0.3.0, the first release of SolarGo as a project of its own, is described in
the changelog. v0.4.0 takes items from the lists below, and:

- running without MQTT, just to watch the installation: an empty
  `mqtt.broker` already turns MQTT off, but the panel header counts the
  disabled MQTT as a problem. Show it as disabled, in grey, and say in the
  README and `docs/DEPLOYMENT.md` that SolarGo runs without MQTT.
- the system view in Home Assistant: MQTT carries only each device's own
  points, so with several devices the totals have to be built from template
  sensors. Publish a "SolarGo System" device with the combined canonical
  metrics (PV, grid, load and battery power, the battery state of charge,
  today's energy and the energy totals), following the `system` settings and
  the battery mode as the panel does.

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
- Solarman V5 transport, for the WiFi data loggers (LSW-3 and similar) that
  many inverters ship with: they take Modbus RTU frames wrapped in the
  Solarman V5 protocol on TCP port 8899, which none of the current transports
  speaks. It needs a logger to test on.
