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

### The Windows installer in the releases

- **Built with every release.** `scripts/windows-installer.sh` makes the
  installer by hand for now; the release workflow should build and publish it.
- **Signed.** Without a signature Windows warns of an unknown publisher, and an
  antivirus may take a new build for a threat. How to sign is not decided yet:
  a free service for open-source projects or a certificate of the author's own.

### Bluetooth on Windows

HelioDash uses the computer's own Bluetooth on Linux only (BlueZ); on Windows a
battery is read over it through an ESPHome proxy. Next, for the BMSes HelioDash
already reads over Bluetooth, such as Seplos:

- **A trial first.** A small program that finds the BMS, connects and reads a
  few registers, checked on a Seplos BMS V3. It writes nothing.
- **Then the transport.** If the link is stable, the computer's own Bluetooth
  becomes a connection on Windows too, and comes with the installer. A library
  for it has to pass the license rules first.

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

- `eastron/sdm120` meter,
- `deye/sg_lp1`, read-only: it reads on one inverter, and its values, above all
  the signs of the grid and battery power, are to be compared with the screen,
- `deye/sg_lp3`, `srne/hesp` and the Voltronic profiles (`voltronic/pi30` and
  its variants), read-only, with the help of their owners,
- the BMS profiles `jbd/bms`, `pace/bms` and `pace/ascii`, read-only,
- `sandisolar/offgrid`, read-only, from a document that names no maker,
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
  Growatt, Must/PowMr), JK BMSes other than the JK-PB series, and devices that
  do not speak Modbus (such as Pylontech). A profile names
  another protocol and an adapter shows the answers as registers, as for the
  JBD and PACE BMSes and Voltronic's PI30; JBD's UP series is not covered yet.
- JK BMSes over Bluetooth. They speak a protocol of their own there, not the
  Modbus of their RS485 port, so it needs Jikong's document and an owner to
  test with; until then `jk/pb` reads the JK-PB series over RS485.
- Linked JK-PB batteries by listening: `jk/pb_listen` is written from a
  recording and runs on the owner's two batteries; the values are to be
  compared with JK's own app.
- Batteries in parallel without a BMS that speaks for all of them, such as linked
  JK-PB ones, compared side by side as those of a Seplos group are: the charge,
  each one's share of the current, the cells and the remarks on the balance.
  They stay devices of their own, and none of them stands for the group.
- Older JK BMSes (the B and BD series) over their serial port, read only, from
  Jikong's document "Communication protocol between monitoring platform and
  BMS" V2.5. Which models speak it is to be checked with an owner.
- The place of Battery Groups on the System tab: without outages to show it moves
  to the other column, above the energy, so it stands elsewhere depending on the
  schedule. It could always stay under the energy flows, with the energy card as
  tall as both; to be tried with many batteries.
