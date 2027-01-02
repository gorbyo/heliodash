# Several devices

One HelioDash instance polls any number of devices: several inverters, a grid
meter, a BMS. Each device has its own profile, telemetry, MQTT topics
and Home Assistant device. The dashboard combines their data into one view of
the installation.

## Buses and devices

A **bus** is a connection: a serial port or a serial-to-Ethernet gateway. A
**device** is one Modbus slave on a bus.

```yaml
buses:
  - id: main
    port: /dev/serial/by-id/usb-FTDI_RS485-if00-port0
    network_protocol: rtu
    baud_rate: 9600
    data_bits: 8
    parity: N
    stop_bits: 1
    timeout: 3s
  - id: garage
    port: tcp://192.168.6.50:8001
    network_protocol: modbus_tcp
    timeout: 3s

devices:
  - id: inverter
    name: House inverter
    bus: main
    slave_id: 1
    profile: srne/asp
  - id: meter
    name: Grid meter
    bus: main
    slave_id: 2
    profile: eastron/sdm120
  - id: garage
    name: Garage inverter
    bus: garage
    slave_id: 1
    profile: srne/asp_sh3
```

- Devices on one bus share its connection and take turns: a poll cycle or a
  verified write of one device completes before the next device speaks.
  Each needs its own slave ID on that bus.
- A bus left out of the settings defaults to 9600 8N1 and a 3 s timeout.
- Device and bus IDs use `a-z`, `0-9` and `_`. A device's ID names it in MQTT
  topics and in Home Assistant, so changing it creates a new Home Assistant
  device.
- The web panel's Settings view edits buses and devices. Saving applies the
  change without a restart: added devices start, removed devices stop, and a
  device moved to another bus reconnects.

## MQTT and Home Assistant

Each device publishes under its own topic prefix:

| Setting | Default |
|---|---|
| `devices[].topic_prefix` | `<mqtt.topic_prefix>/<device id>` |

States go to `<prefix>/state/<point>` and commands are read from
`<prefix>/command/<point>`. `<mqtt.topic_prefix>/availability` says `online`
while HelioDash runs and `offline` when it stops; the broker says so itself,
within a minute, when HelioDash or its host is gone at once, and all entities
become unavailable. Each device's `<prefix>/availability` is `online` while that
device answers; it turns `offline` after 5 minutes without an answer, longer
with slow polling. A device with the prefix of `mqtt.topic_prefix` itself uses
`<prefix>/device_availability`. In Home Assistant only the entities of the
silent device become unavailable; those of storm charge stay, as HelioDash
knows their state.

In Home Assistant each device appears under its name, with `identifiers` set
to the device ID and entity unique IDs `<device id>_<point>`. Removing a
device removes its entities.

### The HelioDash System device

With two devices or more, Home Assistant also gets a **HelioDash System**
device with the combined metrics of [the system view](#the-system-view), so
totals need no template sensors:

| Entity | Metric |
|---|---|
| PV power, Grid power, Load power, Battery power | `pv_power`, `grid_power`, `load_power`, `battery_power` (W) |
| Battery state of charge | `battery_soc` (%) |
| PV energy, Grid import, Grid export, Load energy today | `pv_energy_today`, `grid_import_energy_today`, `grid_export_energy_today`, `load_energy_today` (kWh) |
| PV energy, Grid import, Grid export, Load energy total | the same with `_total` (kWh) |
| Battery charge total, Battery discharge total | `battery_charge_energy_total`, `battery_discharge_energy_total` (kWh) |
| Grid available, Grid changed | `grid_available` (on or off) by the inverters' grid voltage and `grid_changed`, when it last came or went; see [Is the power on](#is-the-power-on); these come with one device too |
| Planned outage, Planned outage start, Planned outage end, Weather warning | `outage_scheduled` (on or off), `outage_start`, `outage_end`, `weather_warning` from the [outage sources](#outages-and-weather-warnings); these come with one device too |
| Tariff zone, Grid cost today, Grid cost this month | `tariff_zone` (day or night), `grid_cost_today`, `grid_cost_month` in the tariff's currency, see [Tariff and grid cost](#tariff-and-grid-cost); these come with one device too |
| Battery remaining capacity | `battery_remaining_capacity` (Ah), from the BMSes or [the counter](#ampere-hour-counter) |
| Battery usable energy, Battery runtime, Battery time to full | `battery_usable_energy` (kWh), `battery_runtime`, `battery_time_to_full` (min), see [Battery runtime](#battery-runtime); these three come with one device too |

- States go to `<mqtt.topic_prefix>/system/state/<metric>`, the device's
  `identifiers` is `solargo_system` and the entity unique IDs
  `solargo_system_<metric>`; discovery sets the entity IDs, such as
  `sensor.solargo_system_pv_power`, the same on every installation. These
  keep `solargo`, the project's former name, so that existing entities and
  their history stay. The device ID `solargo_system` and the
  topic prefix `<mqtt.topic_prefix>/system`, which a device with the ID
  `system` would get, are reserved.
- The values follow the `system` settings and the battery mode, as the
  panel's System tab does, and keep the [sign convention](METRICS.md#sign-convention):
  grid power is positive when importing, battery power when discharging.
- An entity appears once a device reports its metric and goes away when none
  does. The energy entities are `total_increasing`, so they fit the Home
  Assistant energy dashboard.

## The system view

The dashboard shows the installation as a whole. For every
[canonical metric](METRICS.md) of the grid, PV, battery and load, it combines
the values of the devices that report it:

- power, current and energy are summed;
- voltage, frequency, state of charge and temperature are averaged. A PV
  input voltage is averaged over the inputs that read more than 0 V: an
  unused or dark input reads 0 and would otherwise halve the voltage of the
  strings that deliver.

Inverter output and HelioDash's own derived totals are not combined.

The web panel's Live data view has a System tab and a tab per device. The
System tab opens with a sentence on whether the power is on and how long
the battery lasts, and shows only the installation as a whole: the energy flows, the
battery groups and the energy of today and of the month, with the efficiency
computed from the system totals. The efficiency is the load and the export as a
share of the PV, the import and what the battery gave beyond what it took; it is
left out above 100%, when the totals miss a source, such as a generator. The tab leaves out averaged levels such
as the grid voltage. A device tab shows the device's charts of the last 24
hours and its telemetry; for a battery whose BMS reports each cell, also how
far each cell's voltage is from the average. The RAW data and registers in Tools, Controls and the Home
Assistant YAML in Settings each have a device picker; all of them, and an open device tab, follow the same device. A link
such as `/#live/<device id>` opens a device tab.

When two devices measure the same thing, such as an inverter's grid input and
a meter at the grid connection, name the device to use for that part:

```yaml
system:
  grid: [meter]       # only the meter counts for the grid
  battery: [inverter] # only the house inverter's battery
```

A part without a list combines every device. `GET /api/v1/status` returns the
combined metrics in `system`, and MQTT publishes the main ones as the
[HelioDash System device](#the-heliodash-system-device).

### Is the power on

Whether the grid is there is read from the grid input voltage of the
inverters, not from the power: an inverter that runs on battery first takes
nothing from a grid that is there. The grid is on when any inverter reads
170 V or more, and off when all of them read 100 V or less; in between the
last state stays. A change counts once it has held for 20 seconds, so a dip
or a missed read is not an outage. Without a current voltage from any
inverter the state is unknown, not off. So it is until an inverter has read the
grid once: one that is not connected to it never does, and its missing voltage is
no outage. HelioDash first started within an outage therefore says nothing of the
power until it is back.

The time of the last change is kept in `config.yaml.grid.yaml`, written at a
change only, so a restart keeps it while the state holds. When HelioDash
starts without it, as after an update within an outage, it takes the time
from the [history](HISTORY.md): the minute after the last one, within two
days, whose grid voltage was in the other state. Without the history, or
with a change older than that, the time is not known.

The System tab says whether the power is on and since when, marks the grid
in the energy flows, and the Outages card sets it against the schedule: the
outage the schedule has, one it does not have, or power that is on through
a planned outage. The system metrics `grid_available` and `grid_changed`
carry it to MQTT and Home Assistant.

### When the power comes back

A schedule does not know of repairs. While the power is out, the Outages
card has a field for the text that the operator shows for an address, such
as DTEK's "Орієнтовний час відновлення електроенергії – до 20:30
22.12.2026", or for a time alone, the next 20:30. HelioDash takes the time
and the cause from it, shows them in place of the schedule, and says
whether the battery lasts until then. It is entered by hand because DTEK
offers no public API for it. The entry holds until the power is back, in
`config.yaml.expected-return.json`. The planned outages, the charge before
them and the `outage_end` sensor keep to the schedule.

`PUT /api/v1/outages/expected` with `{"text": "20:30"}` does the same, for
the owner only; an empty text forgets it. `GET /api/v1/outages` has it, or
the schedule's end, in `expected` while the power is out.

## Battery modes

How the system view gets the battery depends on how the batteries talk to the
inverters. Set it in Settings → Battery, or in the configuration:

```yaml
system:
  battery_mode: custom   # standard (default), custom or counter
```

- **standard**: the batteries and the inverter talk to each other over the
  BMS link (CAN or RS485), so the inverter knows the real state of charge.
  The system battery comes from the inverters, and battery devices, if any,
  are shown on their own only.
- **custom**: the inverters work by battery voltage, without a BMS link, so
  their state of charge is only an estimate. Each BMS is read over Modbus as
  a device of its own, and the system battery is combined from those
  devices: currents, powers and capacities are summed, voltages and
  temperatures averaged, the state of charge weighted by each group's full
  capacity, and the highest and lowest cell voltages taken across all
  groups. Storm charge then also uses this state of charge, and stops at its
  target SOC even on an inverter without BMS communication.
- **counter**: no BMS is read, and HelioDash counts the ampere-hours itself,
  see [Ampere-hour counter](#ampere-hour-counter).

A battery device is one whose profile sets `kind: battery`, such as the
built-in `rfn/bms` and `seplos/bms_v3`. A `system.battery` list overrides the
mode and names the battery sources directly.

Packs in parallel that share one BMS address, or whose master reports the
whole group, are one device. Packs with their own addresses are separate
devices; they are combined like any other groups.

Example: two inverters on one battery bank of three groups, read through a
gateway with one port per BMS type:

```yaml
buses:
  - {id: inverters, port: "tcp://10.0.0.5:8001", network_protocol: modbus_tcp}
  - {id: rfn, port: "tcp://10.0.0.5:8003", network_protocol: modbus_tcp, baud_rate: 9600}
  - {id: seplos, port: "tcp://10.0.0.5:8004", network_protocol: modbus_tcp, baud_rate: 19200}
devices:
  - {id: main, name: Main inverter, bus: inverters, slave_id: 1, profile: srne/asp}
  - {id: gsl_51100, name: GSL051100A, bus: rfn, slave_id: 1, profile: rfn/bms}
  - {id: gsl_a16k, name: GSL-W-A16K, bus: rfn, slave_id: 2, profile: rfn/bms}
  - {id: polo, name: Seplos POLO L, bus: seplos, slave_id: 1, profile: seplos/bms_v3}
system:
  battery_mode: custom
```

The System tab's Battery Groups panel has a row for each battery device, with
its charge, current and temperature; the row opens the battery's own tab.

### Batteries inside a group

Some BMSes report a parallel group as one battery and each battery of it at
an address of its own. Name the group in `part_of` of each battery, or choose
it in Settings under "Part of the battery group":

```yaml
devices:
  - {id: polo, name: Seplos POLO L, bus: seplos_ble, slave_id: 0, profile: seplos/bms_v3_system}
  - {id: polo_1, name: Seplos 1, bus: seplos_ble, slave_id: 1, profile: seplos/bms_v3, part_of: polo}
  - {id: polo_2, name: Seplos 2, bus: seplos_ble, slave_id: 2, profile: seplos/bms_v3, part_of: polo}
```

Where the group knows its batteries, as `seplos/bms_v3_system` does, its card
in Settings has the button "Add the group's batteries", which fills in the
rest; check the names and save. Until then the group's tab tells of them.

Such a battery is never added to the system battery, as the group counts it
already. It is read once a minute, or less often with slower polling, and has
no tab of its own: the group's tab compares its batteries side by side, with
the difference of each value and, from 5 A, each battery's share of the
current. The number after a cell's voltage is the cell's. "Cells" under the
table lists every cell's voltage and the cells' temperature sensors, where the
BMS gives them. All values of a battery are in RAW data. MQTT and Home Assistant do
not get it, its silence is no event and does not restart HelioDash. Both
devices may be on the same bus or on different ones. Settings offers only a
group that reports for such batteries: a Seplos group for Seplos batteries, an
`rfn/bms` one for the [batteries on its link](PROFILES.md#rfn-batteries-on-their-link).
Batteries whose BMSes report no group can have one that HelioDash computes, see
below.

#### A group computed by HelioDash

Linked batteries read one by one, such as by `seplos/bms_v3_listen`,
`jk/pb_listen` and `rfn/bms_battery`, or batteries in parallel each with a cable of its own, speak for
themselves only. "Join batteries into a group" in Settings makes one battery of
them: a device with the profile `heliodash/battery_group`, without a bus and a
slave ID, which at least two batteries of one profile name in `part_of`:

```yaml
devices:
  - {id: seplos, name: Seplos, profile: heliodash/battery_group}
  - {id: seplos_1, name: Seplos 1, bus: seplos_link, slave_id: 1, profile: seplos/bms_v3_listen, part_of: seplos}
  - {id: seplos_2, name: Seplos 2, bus: seplos_link, slave_id: 2, profile: seplos/bms_v3_listen, part_of: seplos}
```

- Every 5 s the current, the power, the capacities and the current limits are
  summed, the charge is weighted by capacity, the voltage, the temperature and
  the cycles are means, and the cells' extremes are those of all batteries. The
  current limits are a sum too, which the batteries do not promise to share
  evenly.
- The batteries are read as often as any device, not once a minute.
- MQTT and Home Assistant get the group and not its batteries. With the ID of
  an earlier device, Home Assistant keeps the sensors that both have.
- While one of the batteries is silent, the group does not answer either: it
  names the battery and keeps its last values, as a sum of the others would be
  wrong. So the silence of a battery is an event of the group, and restarts
  HelioDash as that of any device does, except over Bluetooth.
- A battery is in one group only, and a group cannot be in another one.

With two or more such batteries, the group's row in Battery Groups and its tab
say whether they work evenly, from the means of the last 15 minutes:

| Difference | Worth a look | To check |
|---|---|---|
| State of charge | 5 % | 10 % |
| Share of the current, off the one by capacity | by a fifth (40 / 60) | by two fifths (30 / 70) |
| Between the cells of a battery | 30 mV | 50 mV |
| Temperature | 5 °C | 10 °C |

The current is judged from 10 A in one direction, the cells between 20 and 90 %
of charge; both judgements stand for up to a day until the next one. The voltages of the
batteries are not compared, as they are in parallel. The limits are
HelioDash's own, not a manufacturer's: an even pair stays far below them, but
they have not been tried on a faulty battery. No notification is sent.

## Battery runtime

HelioDash estimates how long the system battery carries the load down to a
reserve, and while it charges, how long it takes to be full. The Energy
flows card shows it beside the battery state, and the HelioDash System
device publishes it.

```yaml
system:
  battery_reserve_soc: 10   # the state of charge it counts down to, 0–50 %
  battery_capacity_ah: 300  # only when no BMS reports the capacity
```

- **Usable energy** (`battery_usable_energy`, kWh) is the energy above the
  reserve: the remaining capacity less the reserve share of the full
  capacity, times the battery voltage. The capacities come from the BMSes
  (`battery_remaining_capacity`, `battery_full_capacity`); without them, the
  state of charge times `battery_capacity_ah`. Without either, there is no
  estimate.
- **Runtime** (`battery_runtime`, minutes) is the usable energy divided by
  the draw averaged over the last 30 minutes. Each sample of the draw is the
  larger of the battery's discharge power and the load less PV divided by
  0.9, the inverter efficiency HelioDash assumes. On the grid the runtime
  thus tells how long the battery would last if the grid went now, and a
  grid loss does not change it. Below a draw of 20 W there is none.
- **Time to full** (`battery_time_to_full`, minutes) is given only while the
  battery charges: the energy missing to full divided by the charge power
  averaged over the last 10 minutes. It grows as the charge current falls
  near the top.

Each needs 5 minutes of samples, so there is none just after a start. In
Home Assistant an estimate that cannot be told reads unknown.

## Tariff and grid cost

With a tariff, HelioDash prices the energy taken from the grid:

```yaml
tariff:
  currency: UAH
  day_price: 4.32       # per kWh; the only price without a night zone
  night_price: 2.16
  night_start: "23:00"  # whole local hours; leave both out for one price
  night_end: "07:00"
```

- The import of each zone is the rise of the grid import counters
  (`grid_import_energy_total`) between the zone's start and end, from the
  history, combined across devices like the system view, so a meter named
  under `system.grid` counts alone. The zones are whole hours because the
  history keeps the counters by the hour; they follow HelioDash's local
  time (`TZ`).
- The History view shows, for the system, this month and today, and a row
  per day with the day and night import and the cost. A day marked * has
  hours without counter data; its import counts from the first reading or
  to the last one.
- `GET /api/v1/tariff/cost?days=31` returns the same, up to 62 days; 404
  without a tariff or without the history.
- The HelioDash System device publishes the zone now and the cost of today
  and of the month, worked out every 5 minutes. The costs restart each day
  and month, so they keep no long-term statistics in Home Assistant.

### Night charging

With a night zone in the tariff, storm charge can charge the battery from
the grid at night by itself. It is off by default: leave it off when the
inverter already charges at night by its own time slots, because a session
turns them off while it runs.

```yaml
storm_charge:
  target_soc: 95
  max_current_a: 50
  timeout: 4h
  night:
    enabled: true
    target_soc: 90      # 0 or left out: storm_charge.target_soc
    max_current_a: 30   # 0 or left out: storm_charge.max_current_a
```

- Once a night, a session starts as late as lets it reach the target half
  an hour before the night ends: the energy missing, from the battery's
  full capacity, at the night current, plus 15% for the current falling
  near the top. What the other inverters took from the battery over the last
  half hour comes off that current, down to half of it: they go on taking it
  during the charge. Without the battery's capacity it starts with the night.
- The session ends at the target, or at the end of the night as its safety
  timeout.
- When another session runs as the charge is due, such as one started by hand,
  the night's starts after it, if the battery is below the night's target then.
- The night is skipped when the battery is already at the target, when less than
  5 minutes of the night are left, or when you stop a session in the night. A start that fails, such as without the grid, is tried
  again every 5 minutes.
- When the grid goes during the session and comes back before the night
  ends, the charge goes on: tried every 5 minutes, from 5 minutes after the
  session ended. So it does when the connection to the inverter was lost in
  between. A session you stop stays stopped.
- The night handled is kept in `config.yaml.night-charge.yaml`, so a
  restart does not charge twice. The storm charge card shows the plan and
  the last night.

## Outages and weather warnings

HelioDash gathers events that may cut the grid off from as many sources as
are listed, and shows them together:

```yaml
site:                   # for weather warnings
  country: UA           # ISO 3166-1 code: picks the sources that serve it
  latitude: 50.45
  longitude: 30.52
outages:
  sources:
    - type: yasno       # a Ukrainian queue schedule
      region: "25"      # YASNO: 25 Kyiv, 3 Dnipro
      dso: "902"        # YASNO: 902 Kyiv; 301 ДнЕМ, 303 ЦЕК in Dnipro
      group: "3.1"
    - type: ical        # any calendar
      name: Line works
      url: https://example.com/outages.ics
      kind: planned     # or possible
    - type: meteoalarm  # weather warnings in Europe, for site.country
      min_severity: severe   # minor, moderate, severe (default), extreme
      language: uk
```

| Type | Where | Events |
|---|---|---|
| `yasno` | Kyiv, Dnipro | Planned outages of a queue from the YASNO app's public API |
| `outage_data_ua` | DTEK Kyiv, Kyiv region, Dnipro, Odesa; Poltava | Planned and possible outages of a queue from the [outage-data-ua](https://github.com/uapowerguardkit/outage-data-ua) project, which collects the operators' pages; `region` is its file: `kyiv`, `kyiv-region`, `dnipro`, `odesa` or `poltava` |
| `ical` | anywhere | Each event of an iCalendar (.ics) file is an outage of `kind`: a utility's calendar, or one kept by hand in Google Calendar and the like. Cancelled events are left out; a repeating event counts once |
| `meteoalarm` | Europe | Weather warnings of the [Meteoalarm](https://meteoalarm.org) feed of the site's country whose area holds the site; `country` names another feed, such as `germany` |
| `nws` | United States | Alerts of the National Weather Service for the site |

A weather source needs the site's `latitude` and `longitude`. Without
them the configuration still saves: the source is not read, says it
waits for them, and shows no warning of coordinates since removed.

- Each source is read every 15 minutes, every 2 after a failure, and its
  last reading is kept in `config.yaml.outages.json`, so that a restart
  without the internet, as in an outage, still has it. A source that fails
  keeps its last events, and the card says it failed.
- Planned outages from every source count alike: the Live view shows them
  as a bar per day for today and tomorrow, with what is now and the next
  outage; possible ones show hatched. Weather warnings in force or ahead
  are listed under them, and are only shown: they start nothing.
- Settings ask for the station's country first and offer only the sources
  that serve it: the queue schedules in Ukraine, Meteoalarm in the 38
  countries it covers, the National Weather Service in the US, and a
  calendar anywhere. They edit one source of each kind; more sources
  listed in `config.yaml` are kept. `GET /api/v1/outages/options` lists
  the countries and their sources.
- `GET /api/v1/outages` returns the sources, the events not yet over and
  the two days.
- The HelioDash System device publishes `outage_scheduled` (on or off), the
  start and end of the current or next planned outage as timestamps
  (unknown with none ahead), and `weather_warning`, the most severe warning
  in force or within a day, `none` without one.
- `storm_charge.before_outage` charges the battery from the grid before
  the next planned outage, see [Charging before an outage](#charging-before-an-outage).
- With night charging, `storm_charge.night.full_before_outage: true`
  charges to 100% in a night when a planned outage holds from the night's
  start to a day after its end. That charge starts with the night, not as
  late as it can: an outage may come hours before its time. Tomorrow's queue schedule usually comes out
  in the evening, before the night.

### Charging before an outage

With an outage source, storm charge can charge the battery before the next
planned outage by itself. Like night charging it is off by default: leave
it off when the inverter charges by its own time slots.

```yaml
storm_charge:
  before_outage:
    enabled: true
    target_soc: 100     # 0 or left out: storm_charge.target_soc
    max_current_a: 40   # 0 or left out: storm_charge.max_current_a
    finish_before_minutes: 75 # 0 or left out: 15
```

- Once an outage, a session starts as late as lets it reach the target
  `finish_before_minutes` (15 by default) before the outage starts, at
  most 12 hours ahead. A schedule's times are approximate, so a larger one
  leaves room for an outage that comes early. The start comes from the
  energy missing, from the battery's full capacity, at the current less
  what the other inverters take, plus 15%, as for the night.
  Without the battery's capacity it starts 12 hours ahead.
- The session ends at the target, or when the grid goes. A schedule's time is
  approximate, so while the grid is still there the charge goes on past it, for
  at most half as long again as the charge should take plus half an hour, and
  never more than 12 hours, or to the outage's time if that is later. When the
  grid goes and comes back within that time, or the connection to the inverter
  does, the charge goes on, after the scheduled time too.
- When another session runs as the charge is due, such as the night's, this one
  starts after it, if the battery is below its target then.
- It is skipped when the battery is already at the target, when less than 5
  minutes are left, or when you stop a session as the charge is due; a start that fails is tried again every 5 minutes, and so is a
  session the grid cut short, as at night.
- The outage handled is kept in `config.yaml.outage-charge.yaml`. An outage
  whose start the schedule moves counts as another; its session is then
  skipped if the battery is already charged.
- The Outages card says when the charge starts and whether the battery
  lasts through the current or next outage at the load of the last half
  hour; the storm charge card shows the plan and the last outage's result.

### The plans in Home Assistant

The device that charges carries a switch and two numbers for each plan
that can run: Night Charge, Night Charge Target SOC and Night Charge
Maximum Current with a night zone in the tariff, and Charge Before Outage
with its target and current with an outage source. They change
`config.yaml` as Settings do, also while a session runs, which they leave
alone. An automation can so fit the plans to what HelioDash does not
know, such as a solar forecast:

```yaml
automation:
  - alias: Night target from tomorrow's solar forecast
    triggers:
      - trigger: time
        at: "22:00"
    actions:
      - action: number.set_value
        target:
          entity_id: number.srne_charger_night_charge_target_soc
        data:
          value: >
            {{ 60 if states('sensor.energy_production_tomorrow') | float(0) > 15 else 95 }}
```

## Ampere-hour counter

A battery without a BMS link has only the inverter's state of charge, which
the inverter guesses from the voltage, so it jumps with the load. HelioDash
can count the ampere-hours instead, in the counter battery mode (Settings →
Battery → Battery data: Counter):

```yaml
system:
  battery_mode: counter
  battery_capacity_ah: 918
  # Full: at least 54.8 V, at most 18 A either way, for 5 minutes.
  battery_full_voltage: 54.8
  battery_full_current_a: 18   # default 2% of the capacity
  battery_full_minutes: 5      # default 5
```

`battery_counter: true`, as the counter was set at first, still reads as
the counter mode.

- It counts the system battery current, the sum over the inverters on the
  battery, every reading, against `battery_capacity_ah`. Inverters on one
  battery that charge and discharge it at once cancel out, as in the
  battery itself.
- The count is held at full while the battery is full. With
  `battery_full_voltage`, as a battery monitor tells it: the system battery
  voltage is at least that, the battery current at most
  `battery_full_current_a` either way, for `battery_full_minutes`. The
  voltage is the inverters' reading, so allow for their error, and set it
  a little under the end of the charge but above any voltage at which an
  inverter only holds the bus: a charger whose float equals its boost ends
  its charge there without the battery being full. Without
  `battery_full_voltage`, a device on the battery that reports a full
  battery, in the float stage on SRNE (see
  [PROFILES.md](PROFILES.md#full-battery)), holds the count at full; this
  suits an inverter whose float stage comes only after a full charge.
- The first count starts from the inverters' state of charge. The count is
  saved next to the configuration, in `config.yaml.battery-counter.yaml`,
  every minute and at a stop. After a start without a saved count, an
  unclean stop, or a gap of more than 2 minutes in the readings, the count
  is approximate until the next full charge: the panel shows ≈ before the
  state of charge and the status API sets `batteryCounter.approximate`.
  Changing the capacity keeps the state of charge.
- The system view's `battery_soc`, `battery_remaining_capacity` and
  `battery_full_capacity` come from the count, so the battery runtime, Home
  Assistant and storm charge use it. The devices keep their own state of
  charge. With one device the HelioDash System device carries the counted
  state of charge and remaining capacity too.
- It only reads: nothing is written to the inverters.

The inverter's current sensor misses small currents and has its own error,
so the count drifts between full charges; a regular full charge keeps it
right.

### Bluetooth through an ESPHome proxy

A BMS with Bluetooth can be read through an ESPHome Bluetooth proxy (an
ESP32 with `bluetooth_proxy: active: true`) instead of a wired bus. HelioDash
speaks the ESPHome native API to the proxy, connects it to the BMS and sends
Modbus RTU frames over BLE: requests are written to one characteristic and
the answers arrive as notifications of another. One bus is one BLE device:

```yaml
buses:
  - id: seplos_ble
    port: esphome://bt-proxy.local:6053   # the proxy's API address
    network_protocol: esphome_ble         # implied by an esphome:// port
    api_key: "base64 key from the proxy's api: encryption: key"
    ble_address: "C8:47:80:12:34:56"      # the BMS
    # ble_notify_uuid: fff1               # defaults, as a Seplos BMS V3 uses
    # ble_write_uuid: fff2
    timeout: 3s
devices:
  - {id: polo, name: Seplos POLO L, bus: seplos_ble, slave_id: 0, profile: seplos/bms_v3_system}
```

- **The proxy serves Bluetooth connections to one API client at a time**,
  the one that subscribed to its advertisements last. When HelioDash connects,
  Home Assistant loses the proxy's Bluetooth (advertisements and
  connections) until it reconnects, and then HelioDash loses it. Give HelioDash
  a proxy of its own, and in Home Assistant disable the integration that
  read the BMS. A Seplos BMS V3 serves more than one Bluetooth client at a
  time and sends every answer to each of them; HelioDash takes only the
  answer that matches its request (see below).
- Several BLE buses on the same proxy share one API connection.
- `slave_id: 0` is allowed on these buses, and on a wire only for
  [listening to JK batteries](PROFILES.md#jk-batteries-by-listening). A Seplos BMS V3 answers it
  over Bluetooth with the combined data of its parallel group, which the
  `seplos/bms_v3_system` profile reads; its packs answer at 1, 2 and so on
  with `seplos/bms_v3`. To read both, make the packs
  [part of the group](#batteries-inside-a-group); otherwise the custom
  battery mode counts the group twice.
- The proxy needs the BMS address type, which HelioDash learns from its
  advertisements. A BMS that does not advertise, because something else is
  still connected to it, is tried as a public address.
- A lost Bluetooth link is retried on the next poll. The watchdog that
  restarts the process when polling stalls skips these devices, since a
  restart does not bring a Bluetooth link back.
- The API key stays in the configuration file. `/api/v1/config` hides it, like
  the MQTT password, behind asterisks.

To try a read before configuring a device:

```bash
ESPHOME_API_KEY='...' go run ./cmd/modbus-probe -port esphome://bt-proxy.local:6053 \
  -ble-address C8:47:80:12:34:56 -slave 0 -input -address 0x2000 -count 26 -timeout 5s
```

### Bluetooth on the host's own adapter

On a host with Bluetooth, such as an Orange Pi Zero 2W or a Raspberry Pi,
HelioDash can read a BLE BMS through the host's own adapter, without an ESPHome
proxy. It talks to BlueZ over the system D-Bus and sends the same Modbus RTU
frames as through a proxy:

```yaml
buses:
  - id: seplos_bt
    port: hci0                            # the host's Bluetooth adapter
    network_protocol: bluez_ble
    ble_address: "C8:47:80:12:34:56"      # the BMS
    # ble_notify_uuid: fff1               # defaults, as a Seplos BMS V3 uses
    # ble_write_uuid: fff2
    timeout: 5s
devices:
  - {id: polo, name: Seplos POLO L, bus: seplos_bt, slave_id: 0, profile: seplos/bms_v3_system}
```

- BlueZ must run (the `bluetooth` service) and the adapter must not be
  blocked: `rfkill unblock bluetooth`, or `echo 0 >
  /sys/class/rfkill/rfkillN/soft` for the `hci0` entry where the `rfkill`
  tool is missing. HelioDash powers the adapter on when it is off; set
  `AutoEnable=true` in `/etc/bluetooth/main.conf` to have BlueZ do it at
  boot.
- When BlueZ does not know the BMS yet, HelioDash scans for it for up to 20 s.
  Connecting and reading the services takes a few seconds; a read then takes
  tens of milliseconds.
- A device may serve more than one client and send every answer to each,
  as a Seplos BMS V3 does. HelioDash takes an answer only when its slave,
  function, length and CRC match its request, and drops the rest.
- `slave_id: 0`, a lost link retried on the next poll and the watchdog work
  as on an ESPHome bus.
- In a container, mount the system bus socket: `-v /run/dbus:/run/dbus:ro`
  (see [DOCKER.md](DOCKER.md#bluetooth)). No device or extra privileges are
  needed.

Verified on an Orange Pi Zero 2W (DietPi, BlueZ 5.82, the onboard UWE5622)
with a Seplos BMS V3 group of two POLO L packs, in Docker, where it reads the
group every poll next to two inverters and two other BMSes: the signal was
strong (−47 dBm), a read takes about 50 ms and a connection about
5 s. The board came with its adapter soft-blocked (`rfkill`); once unblocked,
the state was kept and the adapter came up powered after a reboot. The
Seplos accepted the board and the ESPHome proxy at the same time, which is
how answer matching was found to be needed. To try a read before
configuring a device:

```bash
go run ./cmd/modbus-probe -port hci0 -network-protocol bluez_ble \
  -ble-address C8:47:80:12:34:56 -slave 0 -input -address 0x2000 -count 26 -timeout 5s
```

### Solarman WiFi data loggers

Many inverters ship with a Solarman WiFi stick (LSW-3 and similar) that
answers Modbus RTU frames wrapped in the Solarman V5 protocol on TCP port
8899. A bus with `network_protocol: solarman_v5` speaks it, so the device's
profile works unchanged:

```yaml
buses:
  - id: logger
    port: tcp://192.168.1.50:8899   # the logger's address; 8899 if left out
    network_protocol: solarman_v5
    logger_serial: 2712345678      # the "SN" on the logger's label
    timeout: 5s
devices:
  - {id: inverter, name: Inverter, bus: logger, slave_id: 1, profile: acme/my_inverter}
```

- The logger answers only requests that carry its serial number. With a
  wrong one it stays silent or answers without data, and the read fails.
- Baud rate and parity are the logger's own settings and are ignored here.
- Give the logger a fixed address in the router. Its answers are slower
  than a wired bus: a timeout of 5 s is a safe start.
- Frames the logger sends on its own, such as heartbeats, are skipped.
- Verified with an SRNE ASP inverter behind a Solarman logger: the full
  `srne/asp` profile reads, about 75 ms a request. A logger passes on what the
  inverter answers, so a read across registers the inverter lacks fails with
  exception 2 as on a wire.

#### Newer Deye loggers

A newer Deye logger has a serial number of 12 characters with letters, which
`solarman_v5` cannot carry: that protocol has room for a number only. Such a
logger speaks Modbus TCP on port 502 once its owner turns it on, on the
logger's own web page at `http://<logger>`:

- **Link2**: enabled, protocol Modbus TCP, mode Default;
- **Link1** stays as it is: Deye's cloud uses it.

```yaml
buses:
  - id: logger
    port: tcp://192.168.1.50:502
    network_protocol: modbus_tcp   # no logger_serial
    timeout: 5s
devices:
  - {id: inverter, name: Deye, bus: logger, slave_id: 1, profile: deye/sg_lp1}
```

Port 502 asks for no password, so never open it to the internet on the router.
Seen on one SUN-8K-SG05LP1-EU-AM2-P without a grid: the main values match the
inverter's. Those of the grid are not checked.

#### Trying a read

Before configuring a device:

```bash
go run ./cmd/modbus-probe -port tcp://192.168.1.50:8899 -network-protocol solarman_v5 \
  -logger-serial 2712345678 -slave 1 -address 0x0100 -count 1 -timeout 5s
```

## Storm charge and the clock

Storm charge is a managed charge of the battery from the grid. It works on
every SRNE profile and has been run on the single-phase ASP and the ASP SH3.
A session temporarily changes the inverter's charging settings, applies the
selected battery-side current limit and target SOC, then restores the exact
previous settings after reaching the target, timing out, losing the grid, a
fault or a manual cancellation. Its defaults are under `storm_charge`; the
data to restore after a crash is kept next to the config, in
`<config>.storm-charge-state.yaml`. What it changes on each inverter is in
[inverters/srne/ASP.md](inverters/srne/ASP.md#storm-charge).

An inverter without BMS communication guesses its state of charge from the
voltage, so there the session ends when the battery has held the charge
voltage for some minutes. When the state of charge is measured, by BMSes in
the custom battery mode or by the ampere-hour counter once it is no longer
approximate, the session ends at the target SOC or at that voltage, whichever
comes first. A BMS that stops answering leaves it to the voltage, and so does
a target of 100%, so that the battery is charged full.

Storm charge runs on one device, set by `storm_charge.device` or the Storm
charge device field in Settings → Grid charge. Left empty, it is the first device
that offers the `storm_charge` feature, else the first that can charge from
the grid, so moving devices could move storm charge too; naming the device
keeps it in place:

```yaml
storm_charge:
  device: inverter   # a device that can charge from the grid
```

A named device that cannot charge from the grid is accepted and offers no
storm charge, so the panel shows none. Its Home Assistant controls belong to
that device. The inverter clock panel
shows the selected device's clock when its profile has a `clock` block.

A device with the `clock` feature also gets, in Home Assistant:

- **Sync Inverter Clock**, a button that, as Sync now in the panel's Controls, sets the device clock to HelioDash's
  local time and reads it back;
- **Inverter Clock Drift**, a sensor of how many seconds the device clock
  runs ahead of HelioDash's, negative when it lags, updated at each read of
  the clock (the slow poll).

HelioDash can keep the clocks right by itself. With `clock_sync.auto` on,
or **Correct the clocks automatically** in Settings → Devices, it syncs the
clock of every device with the `clock` feature and a drift sensor when the
drift passes `clock_sync.max_drift` (30 seconds by default, 10 seconds to 10
minutes):

```yaml
clock_sync:
  auto: true
  max_drift: 30s
```

A sync goes through the same checks as the button below. It is tried at
most once an hour per device, whether it worked or not, and only when two
reads in a row, in the last few slow polls, show the drift: an SRNE inverter
now and then gives its clock a whole minute behind. It waits while the host clock is
not synchronised by NTP, as the kernel reports it (`adjtimex`), or while
the kernel's bound on the host clock's error is above half the limit, at
most 10 seconds, so a host that lost its time does not pass it on. On a
host whose NTP client runs only now and then, such as DietPi's hourly
timesyncd, that bound grows between the updates by about 2 seconds an
hour. Outside Linux the NTP state cannot be read, and no automatic sync
runs. Each sync, failure and wait is logged. It is off by default.

Instead, a Home Assistant automation can press the button every night, or
when the drift exceeds a limit:

```yaml
automation:
  - alias: Keep the inverter clock right
    triggers:
      - trigger: numeric_state
        entity_id: sensor.srne_main_inverter_clock_drift
        above: 30
      - trigger: numeric_state
        entity_id: sensor.srne_main_inverter_clock_drift
        below: -30
    actions:
      - action: button.press
        target:
          entity_id: button.srne_main_sync_inverter_clock
```

The inverter keeps local time without a zone, so HelioDash writes its own
local time and reads the drift in it. Set HelioDash's time zone to the
inverter's: `TZ=Europe/Kyiv` in a container, the host's zone otherwise. When
the zone is UTC only because none was set, which in a container is the
default, the button refuses and the log says why; `TZ=UTC` is accepted for
an inverter that keeps UTC. It also refuses when the device clock is more
than 15 minutes off HelioDash's: a drift does not grow that large, a time zone
that differs from the inverter's does. Set such a clock once from the
Controls view; a clock that was never set, and reads as invalid, is synced.

## Device order

The order of `devices` is the order of the device tabs in the web panel and
of the devices in the status. Settings → Devices groups them into inverters,
batteries and meters and saves them in that order; the ↑ and ↓ buttons of a
device move it among those of its kind. Requests to the HTTP API without `?device=` address
the first device. MQTT topics, Home Assistant entities and the history are
keyed by device ID, so the order does not change them.

## HTTP API

See [API.md](API.md#devices) for how requests name a device.

## Coming from srne-inverter-to-mqtt

HelioDash does not read the single-device layout of
[`srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt), with
one `device:` and one `serial:` section, and refuses to start with it. Rewrite
the file: the `serial:` settings become a bus in `buses`, and the device an
entry in `devices` with `bus`, `slave_id` and `profile` (`srne/asp`, for
example) instead of `inverter_type`. To keep the Home Assistant entities and MQTT
topics, give the device the ID its entities use (the old device name in
lower case with other characters as `_`, so `srne-main` becomes `srne_main`)
and the old `mqtt.topic_prefix` as its `topic_prefix`.
