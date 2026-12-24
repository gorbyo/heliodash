# Roadmap

What is planned next, in this order. Finished work is in
[`CHANGELOG.md`](CHANGELOG.md).

## What belongs here

HelioDash is about one solar station. Something new belongs here when it
answers one of its owner's questions, and Home Assistant does not do it
better:

- What is happening now?
- Will the battery last?
- When does the power go out, and will the battery be charged by then?
- What does it cost?
- Does everything work?
- How do I connect my equipment?

## Next release

### Impossible readings

A BMS can give an impossible value, such as a state of charge of 248%.
The end of a storm charge is guarded against it, its start is not: the average
of the system could pass the target, and the charge of a night or before an
outage would be skipped as not needed. Such values are to be dropped where
they are read, so that no plan, notification, chart or Home Assistant entity
sees them.

### Backup and restore

A full archive from the panel: `config.yaml`, the user's `profiles/` and a
consistent SQLite snapshot of `history.db`, to download and to restore on
another machine. Saves from the panel already back up `config.yaml`, but next
to it, on the same disk or memory card.

### A simpler panel

Nothing is taken away:

- **Expert tools in one place.** The profile tools, the register reader and
  the diagnostics file go to a section of their own.
- **Fewer settings at first sight.** Each settings page shows the main ones,
  and the rest on request.

## Later

### Link health

The requests of each device are counted by the hour, with repeats, losses,
their causes and the time to an answer, and are in the diagnostics file. Next:
a line with the last 24 hours on the device's card, advice on what to check,
such as RS485 wiring or the Wi-Fi of a logger, and a Home Assistant sensor.

### Grid and house meters over MQTT

An inverter's own sensors are not very accurate, and a separate meter is.
HelioDash publishes to MQTT and takes commands there, but does not read a
meter from it yet:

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

### History views and battery health

`history.db` already retains hourly statistics permanently, while the History
tab currently shows only 24 hours, 7 days and 30 days:

- **Long-range history.** Month, year and custom date range views in the
  panel, with monthly energy bars and the share of the load covered without
  the grid.
- **Battery health trends.** Long-term trends from the stored history: the
  daily and monthly largest cell voltage spread at full charge, SOH and
  cycles, and the real charge and discharge efficiency over time.

### Kiosk view and remote access

Instead of maintaining separate iOS and Android apps, HelioDash will cover
phone and wall-display use directly from the embedded web panel:

- **Wall-tablet kiosk view.** A compact, distraction-free screen showing live
  power flow, battery state of charge, estimated runtime and the next
  scheduled outage, for the guest login.
- **Remote access guide.** Short deployment instructions for reaching a local
  HelioDash instance over Tailscale, WireGuard or an HTTPS reverse proxy,
  keeping the service fully local with no cloud relay.

### Discovery

LAN discovery of Solarman V5 loggers (UDP broadcast on port 48899), and BLE
scanning through BlueZ or an ESPHome proxy, so that a device can be picked
from a list instead of entering its address by hand.

### Storm charge with every inverter of a shared battery

A session manages one inverter, `storm_charge.device`; the others on its
battery keep feeding their load from it (on the author's system one ASP
charged at 78 A while the other drew 48 A). The session would switch them to
carry their load from the grid (output Solar, Utility, Battery on SRNE),
restore them with the charging one, and follow the system battery for
progress. It writes to several inverters, so it needs a design of its own
first.

## Hardware verification

Profiles that are written from the vendor documents but not yet checked on a
device:

- `seplos/bms_v3` on a single pack (the parallel group profile is verified),
- `eastron/sdm120` meter,
- `deye/sg_lp1` and `deye/sg_lp3`, read-only, with the help of their owners,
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

- A solar forecast (such as Open-Meteo, from the site and the array) to
  lower the night target when tomorrow is sunny and no outage is ahead.
  Home Assistant has forecast integrations, and the night and
  before-outage plans are Home Assistant controls, so an automation can do
  this today.
- Storm charge on a weather warning from a chosen severity (Meteoalarm,
  NWS). The warnings are read and shown, and the session would be the one
  that charges before a planned outage, with the warning's start as its
  deadline.
- More scenarios on the temporary settings and rollback of storm charge,
  such as keeping the battery full ahead of an outage by carrying the load
  from the grid on every inverter without charging, and quiet low-current
  night charging.
- Home Assistant entity names in a chosen language, with entity IDs kept in
  English.
- CSV export of the history.
- Deye beyond the basics, once the profiles are verified: the high-voltage
  HP3 models and settings.
- Point names instead of IDs in the audit log.
- A choice of notifications for each Telegram chat.
- Changing the charge plans while a charge runs.
- More hardware families: Modbus profiles for common inverters (such as
  Growatt, Must/PowMr), and devices that do not speak Modbus
  (such as JK BMS, JBD, Pylontech and Voltronic PI30). Those would reopen
  the v0.7.0 decision that every device speaks Modbus and is described by a
  profile, so they need a design of their own first.
