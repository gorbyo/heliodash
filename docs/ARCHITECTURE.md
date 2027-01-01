# Architecture

HelioDash is one Go binary. It polls devices over Modbus, or in a
protocol of their own as some BMSes and Voltronic inverters need, combines their data
into a view of the whole installation, keeps its history, publishes it to
Home Assistant over MQTT and serves a web panel. This page shows how the
parts fit; the pages linked from each section go into detail.

## Data flow

```text
 serial / TCP / BLE        drivers               runtime state            outputs
┌──────────────────┐   ┌───────────────┐    ┌────────────────────┐   ┌──────────────────┐
│ bus (modbus.Bus) │──▶│ device service│──▶ │ state.Store        │──▶│ MQTT + discovery │
│ one connection,  │   │ polls points  │    │ per-device values, │   │ web panel / API  │
│ several devices  │◀──│ writes points │    │ service status     │   │ history (SQLite) │
└──────────────────┘   └───────────────┘    └─────────┬──────────┘   └──────────────────┘
                                                      ▼
                                            system view (canonical
                                            metrics of all devices)
```

1. A **bus** is one connection: a serial port, an RTU-over-TCP or Modbus TCP
   gateway, a Solarman logger, or Bluetooth through the host's adapter or an
   ESPHome proxy. Devices on one bus share it and
   differ by slave ID; requests to them never interleave.
2. A **device service** polls one device through its bus, in a fast and a
   slow cycle, and writes its settings. What to read and how to decode it
   comes from the device's driver.
3. The **runtime state** keeps the latest telemetry of each device and the
   status of each service (Modbus, MQTT, web).
4. The **system view** combines the canonical metrics of all devices into
   one installation: PV and battery from the inverters or the BMSes, the
   grid from a meter, and so on.
5. **Outputs** read the state: MQTT publishes it with Home Assistant
   discovery, the HTTP API serves it to the web panel, and the history loop
   averages it into SQLite every minute.

## Packages

| Package | Role |
|---|---|
| `cmd/heliodash` | The service, and the `profile` and `password` subcommands. |
| `cmd/modbus-probe` | Reads raw registers from a device, to map a new one. |
| `internal/app` | Wires everything: loads the configuration, starts buses, device services, MQTT, HTTP, history, storm charge and the watchdog, and starts, stops or reconnects device services when a saved configuration changes them. |
| `internal/config` | The YAML configuration, its defaults, validation and the hiding of secrets in the API. |
| `internal/modbus` | Buses and transports (RTU, RTU over TCP, Modbus TCP, Solarman V5, Bluetooth through ESPHome or BlueZ) and the per-device polling and write service. |
| `internal/jbd` | The protocol of JBD BMSes, laid out as registers for `internal/modbus`. |
| `internal/pace` | The ASCII protocol of PACE BMSes, laid out as registers for `internal/modbus`. |
| `internal/rfn` | What linked batteries with an RFN BMS answer to the first one; HelioDash only listens there. |
| `internal/jk` | The states that linked JK-PB BMSes put on their common line; HelioDash only listens there. |
| `internal/pi30` | Voltronic's protocol 30, laid out as registers for `internal/modbus`. |
| `internal/batterybalance` | Whether the batteries of a parallel group work evenly. |
| `internal/launcher` | The data folder, the log and the panel's address on Windows, for the service and its helper. |
| `internal/esphome` | ESPHome native API client, enough for a Bluetooth proxy. |
| `internal/driver` | The contract between the core and hardware code: points, features, write preparation. |
| `internal/drivers/modbusprofile` | The profile engine: every device is described by a YAML profile, built in or user-supplied. |
| `internal/registers` | Point definitions and decoding of register values. |
| `internal/metrics` | Canonical metrics: vendor-neutral IDs, units and sign convention. |
| `internal/system` | The system view across devices. |
| `internal/ahcounter` | The ampere-hour counter for a battery without a BMS link. |
| `internal/batteryruntime` | How long the battery lasts, and how long until it is full. |
| `internal/outages` | Planned outages and weather warnings from the configured sources. |
| `internal/tariff` | The price of grid energy: one price, or a day and a night zone. |
| `internal/state` | Runtime state shared by the services. |
| `internal/mqtt` | MQTT publishing, command topics and Home Assistant discovery. |
| `internal/homeassistant` | Home Assistant's WebSocket API, to keep the add-on's dashboard. |
| `internal/supervisor` | The Home Assistant Supervisor, for the add-on's MQTT broker. |
| `internal/httpapi` | The HTTP API, the panel's static files and the login. |
| `internal/auth` | The panel password, sessions and the login limiter. |
| `internal/history` | The SQLite history of canonical metrics. |
| `internal/backup` | The archive of an installation: writing, checking and reading it. |
| `internal/linkquality` | How each device's requests get through, by the hour. |
| `internal/diagnostics` | The diagnostics file. |
| `internal/notify` | Messages of events to Telegram and webhooks, with a queue for the time without the internet. |
| `internal/stormcharge` | Managed grid-charging sessions with crash recovery. |
| `internal/inverterclock` | The device clock value and its SRNE encoding. |
| `internal/hostclock` | Whether NTP keeps the host clock, before a device clock is set from it. |
| `internal/serialdetect` | Lists serial ports for the panel. |
| `internal/buildinfo` | Version, commit and build date. |
| `web/dist` | The web panel: plain HTML, CSS and JavaScript, embedded into the binary, no build step. |

## Profiles and canonical metrics

A device's YAML profile lists its points (register, type, scale, unit,
writability) and maps them to canonical metrics such as `pv_power` or
`battery_soc`. The profile engine turns it into the `driver.Driver` the core
uses. The core, the system view, the panel's dashboard, the history and
storm charge read only canonical metrics, so they work with any device.
Optional features, such as the clock or storm charge, are interfaces in
`internal/driver`; the profile engine implements them from the profile's
blocks. See [PROFILES.md](PROFILES.md) and
[METRICS.md](METRICS.md).

## Writes

A write goes from the panel, the API or an MQTT command topic to the device
service. The point must be writable; the value is checked against the
point's range and options and the driver's rules (such as the order of
battery voltages), the driver may prepare the device, and the service reads
the register back to confirm it. Storm charge locks the settings it manages
while it runs.

## Storm charge

A session charges the battery from the grid to a target state of charge,
then restores the settings it changed: on completion, timeout, grid loss,
a fault, cancellation, or at the next start after a crash. The settings it
captured are kept in a recovery file next to the configuration.

## Web panel and API

The panel is a single page in `web/dist`, translated with dictionaries in
`web/dist/locales`. It talks to the JSON API in `internal/httpapi`. Every
endpoint but `/healthz` and the login needs a session cookie, set after the
panel password is entered; requests that browsers send from another site
are rejected.

## Files next to the configuration

| File | Content |
|---|---|
| `config.yaml` | The configuration; the panel's Settings write it. |
| `auth.json` | The panel password hash and the session signing key. |
| `history.db` | The history; see [HISTORY.md](HISTORY.md). |
| `config.yaml.storm-charge-state.yaml` | The storm charge recovery file, during a session. |
| `config.yaml.<name>.yaml`, `.json` | Small state kept across restarts: the battery counter, the grid, the outages and the expected return, the charge plans, link quality, last answers and the message queue. |
| `backups/` | The former `config.yaml` of each save, and the data from before a restore. |
| `profiles/<vendor>/` | User Modbus profiles, one folder per vendor. |
