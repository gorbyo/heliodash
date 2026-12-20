# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next: storm charge on a schedule

Planned, without a release number yet. Storm charge already charges the
battery from the grid to a target state of charge and restores the settings
afterwards; what is missing is starting it by itself. The first two items
add a trigger, the third makes the session charge the battery that several
inverters share, and the fourth feeds night charging. All of them reuse the
same session, with its limits, timeout and rollback.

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
- **Every inverter on the shared battery.** Storm charge manages one
  inverter, `storm_charge.device`. When others share its battery, they keep
  feeding their load from it: on the author's system one ASP charged at
  78 A while the other drew 48 A, so the battery got 31 A and did not reach
  the voltage target before the timeout. The session also switches the
  other inverters on the system battery to carry their load from the grid
  (output Solar, Utility, Battery on SRNE), and restores them with the
  charging one. The progress and the voltage stop follow the system
  battery, from the BMS when there is one.
- **Solar forecast.** An optional PV generation forecast (such as Open-Meteo,
  from the site coordinates and array size) for night charging: when
  tomorrow is sunny and no outage is scheduled, the night target is lowered
  to leave room for solar; when it is cloudy or an outage is ahead, the
  battery is charged to the full target. Off by default; without internet
  access night charging uses the full target.

## Battery runtime

Planned, without a release number yet.
Estimate how long the system battery lasts at the present load, down to the
inverter's low state of charge cutoff, and while it charges, how long it
takes to reach full. The load is averaged over the last half hour so that a
kettle does not swing the estimate. The remaining energy comes from the
remaining capacity the BMSes report, or, when there is no BMS, from the
state of charge and a battery capacity set in the configuration. The
estimate is shown in the panel and published to Home Assistant. With outage
schedules it also tells whether the battery lasts through the next outage.

## Ampere-hour counter without a BMS

Planned, without a release number yet. A battery without a BMS link has
only the inverter's state of charge, which is guessed from the voltage and
jumps with the load. HelioDash will count ampere-hours from the battery
current the inverter reports, against a battery capacity set in the
configuration, and reset the count to full when the inverter ends a charge
in the float stage. The count survives a restart, and after an unclean stop
it is marked as approximate until the next full charge. It gives a state of
charge in the panel and in Home Assistant, and the battery runtime and storm
charge use it when no BMS reports one. It only reads: it writes nothing to
the inverter. The inverter's current sensor misses small currents, so the
count may need a correction from the power balance of grid, PV and load.

## Automatic clock correction

Planned, without a release number yet. Today the drift sensor and the sync
button keep the inverter clock right only through a Home Assistant
automation. HelioDash will do it by itself: when a device with the `clock`
feature drifts further than a limit set in the configuration, it syncs the
clock with the same checks as the button, which refuses a missing time zone
and a clock more than 15 minutes off. It syncs only while the host clock is
synchronised by NTP, as the kernel reports it, so a host that lost its time
does not spread it to the inverters. Off by default; each sync is logged.

## Information and full modes

Planned, without a release number yet. HelioDash gets two modes, set in the
configuration and in the panel's settings:

- **Information** (the default): what the installation does, without raw
  data or control. The panel shows the dashboard, the device views and the
  history, but not the raw Modbus data, the controls or the settings that
  write to devices. Writes are refused by the service itself, from the API
  and from MQTT command topics, not only hidden in the panel. Storm charge
  and the clock sync are controls, so they are not offered either.
- **Full**: everything there is today. Switching to it shows a warning that
  wrong settings can damage the battery or the inverter, or void its
  warranty, and asks for confirmation.

Home Assistant gets the entities of the mode: in information mode the
sensors of canonical metrics and the device's status, without raw register
sensors, controls (numbers, selects, switches, buttons, texts) or storm
charge. A change of mode publishes the new set and removes the discovery of
the entities the mode leaves out, so Home Assistant does not keep stale
ones. The generated Home Assistant dashboard follows the mode.

Open question: a configuration from before this feature has no mode, so it
would start in information mode and lose its controls in Home Assistant
until full mode is chosen; the release notes must say so.

Next to the global mode, a separate read-only viewer role (a second password
or an optional local read-only view) lets the owner keep full mode while
giving household members or a wall display safe view-only access to live
data, history and outage status.

## Events, audit log and notifications

Planned, without a release number yet. Minute and hour averages smooth over
discrete events. HelioDash will record key state transitions in `history.db`
and notify without requiring Home Assistant:

- **Events and outages.** Log grid loss and restoration (with outage duration
  and battery level), inverter and BMS faults or warnings, and storm charge
  sessions. Show them as a timeline, as markers on the history charts, and as
  a monthly summary of outages and hours carried on battery.
- **Audit log.** Record every write to a device: time, source (panel, MQTT,
  storm charge), register, previous and new values, and confirmation result.
- **Notifications.** Send concise alerts for a fixed set of system events
  (grid loss with estimated battery runtime, grid return, low state of
  charge, storm charge outcome, inverter fault, device offline) over MQTT and
  Home Assistant, as well as directly through a Telegram bot or a generic
  webhook (such as ntfy or Gotify) for standalone installations.

## Mobile web app (PWA) and kiosk view

Planned, without a release number yet. Instead of maintaining separate iOS and
Android apps, HelioDash will cover phone and wall-display use directly from
the embedded web panel:

- **Installable web app (PWA).** A web app manifest, icons and theme
  metadata, so the panel can be added to a phone's home screen and opens
  without the browser's bars. Today there is only `favicon.svg`: the manifest
  needs PNG icons of 192 and 512 px with a maskable one, and iOS needs an
  `apple-touch-icon`, as it does not take SVG.
- **Wall-tablet kiosk view.** A compact, distraction-free screen showing live
  power flow, battery state of charge, estimated runtime and the next
  scheduled outage, paired with the read-only viewer access.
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

## Profile tooling in the panel

Planned, without a release number yet. Make testing and verifying community
device profiles possible without shell access:

- **Profile management in full mode.** Upload, validate (`profile check`) and
  reload user YAML profiles directly from Settings.
- **Read-only register probe and diagnostic snapshot.** A panel equivalent of
  `modbus-probe` (read-only, full mode) for verifying register addresses, and
  a diagnostic bundle made with one button (the configuration with secrets
  removed, bus health and a raw register snapshot) for issue reports and
  profile verification.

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
- More scenarios on the temporary settings and rollback of storm charge,
  such as keeping the battery full ahead of an outage by carrying the load
  from the grid (what "Every inverter on the shared battery" does for the
  other inverters, applied to all of them without charging) and quiet
  low-current night charging.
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
