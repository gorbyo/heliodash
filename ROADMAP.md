# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Audit log

Planned next. HelioDash records outages, storm charges, device faults and
devices that do not answer in `history.db`, see
[HISTORY.md](docs/HISTORY.md#outages), and
[tells of them](docs/NOTIFICATIONS.md). Next on that base:

- **Writes to the devices.** Record each one: time, source (panel, MQTT,
  storm charge, clock correction), setting, previous and new values, and
  whether the device confirmed it.
- **HelioDash's own settings.** Record what changed in the configuration, with
  the secrets left out.

## Profile tooling in the panel

Planned, without a release number yet. Make testing and verifying community
device profiles possible without shell access:

- **Read-only register probe and diagnostic snapshot.** A panel equivalent of
  `modbus-probe` (read-only, full mode) for verifying register addresses, and
  a diagnostic bundle made with one button (the configuration with secrets
  removed, bus health and a raw register snapshot) for issue reports and
  profile verification.
- **Profile management in full mode.** Upload, validate (`profile check`) and
  reload user YAML profiles directly from Settings.

## Onboarding, per-device availability and link health

Planned, without a release number yet.

- **Per-device MQTT availability.** Publish availability per device
  (`<device_prefix>/availability`) in addition to the service topic, so a
  single offline inverter or Bluetooth BMS is marked unavailable in Home
  Assistant without affecting the rest.
- **Connection test and discovery.** Add a connection test in Settings before
  saving a bus or device, LAN discovery of Solarman V5 loggers (UDP broadcast
  on port 48899), and BLE scanning through BlueZ or an ESPHome proxy so a BMS
  can be picked from a list instead of entering its MAC address by hand.
- **Link health metrics.** Track and show 24-hour communication quality per
  bus and device (poll success rate, timeouts, write retries and response
  time) to diagnose noisy RS485 wiring or unstable WiFi loggers.

## Grid and house meters over MQTT

Planned, without a release number yet. An inverter's own sensors are not
very accurate, and a separate meter is. HelioDash publishes to MQTT and takes
commands there, but does not read a meter from it yet:

- **Meters from Zigbee2MQTT.** Read power, voltage, current and energy of a
  meter from the broker HelioDash uses. Read-only.
- **On the grid side, one or several.** A station can be fed by two suppliers,
  each with its own meter: every meter gets a card and history, their sum is
  the station's grid, and the cost follows each meter's own tariff.
- **On the house side, after the inverters, one or several.** Their sum is the
  station's load, which the battery runtime and the energy balance then use.
- **Stale readings are dropped.** Such meters report irregularly, and one on
  the grid side goes silent in an outage, so its silence does not count as
  one: that stays with the inverters.

Only what measures the station's grid or load belongs here. Sockets, sensors,
relays and automations stay with Home Assistant.

## Kiosk view and remote access

Planned, without a release number yet. Instead of maintaining separate iOS and
Android apps, HelioDash will cover phone and wall-display use directly from
the embedded web panel:

- **Wall-tablet kiosk view.** A compact, distraction-free screen showing live
  power flow, battery state of charge, estimated runtime and the next
  scheduled outage, for the guest login.
- **Remote access guide.** Short deployment instructions for reaching a local
  HelioDash instance over Tailscale, WireGuard or an HTTPS reverse proxy,
  keeping the service fully local with no cloud relay.

## History views and battery health

Planned, without a release number yet. `history.db` already retains hourly
statistics permanently, while the History tab currently shows only 24 hours,
7 days and 30 days:

- **Long-range history.** Month, year and custom date range views in the
  panel, with monthly energy bars and the share of the load covered without
  the grid.
- **Battery health trends.** Long-term trends from the stored history: the
  daily and monthly largest cell voltage spread at full charge, SOH and
  cycles, and the real charge and discharge efficiency over time.

## Hardware verification

Profiles that are written from the vendor documents but not yet checked on a
device:

- `seplos/bms_v3` on a single pack (the parallel group profile is verified),
- `eastron/sdm120` meter,
- `srne/asp_sh3` additions made on single-phase units, which need a
  three-phase unit to confirm,
- storm charge on `srne/hesp_sh3`, and on `srne/asp_sh3` since it sets the
  charger source priority to Hybrid; both still enable the timed charge
  window, and whether the `srne/asp` recipe without time slots works there
  is to be checked,
- on `srne/asp`, that the output on Utility alone does not charge from the
  grid with the charger on Hybrid: seen once, to be checked again by hand.

## Quality

- Tests for `cmd/*` and `internal/serialdetect`.
- Checks of the web panel beyond syntax, such as that every interface string
  has a Ukrainian translation.

## Ideas

Not planned yet; open an issue to discuss.

- A full backup and restore archive from the panel (`config.yaml`,
  user `profiles/` and a consistent SQLite snapshot of `history.db`). Saves
  from the panel already back up `config.yaml`.
- A solar forecast (such as Open-Meteo, from the site and the array) to
  lower the night target when tomorrow is sunny and no outage is ahead.
  Home Assistant has forecast integrations, and the night and
  before-outage plans are Home Assistant controls, so an automation can do
  this today.
- Storm charge on a weather warning from a chosen severity (Meteoalarm,
  NWS). The warnings are read and shown, and the session would be the one
  that charges before a planned outage, with the warning's start as its
  deadline.
- Storm charge on every inverter of a shared battery. A session manages one
  inverter, `storm_charge.device`; the others on its battery keep feeding
  their load from it (on the author's system one ASP charged at 78 A while
  the other drew 48 A). The session would switch them to carry their load
  from the grid (output Solar, Utility, Battery on SRNE), restore them with
  the charging one, and follow the system battery for progress.
- More scenarios on the temporary settings and rollback of storm charge,
  such as keeping the battery full ahead of an outage by carrying the load
  from the grid on every inverter without charging, and quiet low-current
  night charging.
- Home Assistant entity names in a chosen language, with entity IDs kept in
  English.
- CSV export of the history.
- An API token for scripts, next to the panel password.
- A Prometheus `/metrics` endpoint for standalone Linux monitoring without
  MQTT.
- An optional Modbus TCP proxy that queues requests, so another local tool
  can read a device without competing with HelioDash over a single RS485
  line or Solarman logger.
- More hardware families: Modbus profiles for common inverters (such as
  Deye/Sunsynk, Growatt, Must/PowMr), and devices that do not speak Modbus
  (such as JK BMS, JBD, Pylontech and Voltronic PI30). Those would reopen
  the v0.7.0 decision that every device speaks Modbus and is described by a
  profile, so they need a design of their own first.
