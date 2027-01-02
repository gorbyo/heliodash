# Device profiles

Every device HelioDash reads is described by a YAML profile: its data
points, values computed from them, writes sent before every write (such as an
unlock command), rules between settings, the device clock and storm charge.
No Go code is needed per device. Every device speaks Modbus; the transport
(RTU, RTU over TCP, Modbus TCP, Solarman V5, Bluetooth) belongs to the bus,
and the vendor's conventions on top of Modbus to the profile.

## Selecting a profile

```yaml
devices:
  - id: meter
    name: Grid meter
    bus: main
    slave_id: 2
    profile: eastron/sdm120   # vendor/model, without .yaml
```

In the web panel, choose the manufacturer and then the model of each device
under Settings. A meter usually shares the RS485 line of the inverter: give it
its own slave ID on the same bus (see [DEVICES.md](DEVICES.md)).
`GET /api/v1/profiles` lists the profiles a device can use and the folder of
your own.

A profile is named `vendor/model`. The vendor is the one that defines the
register map, not the brand on the case: `rfn/bms` reads the RFN BMS
whoever builds it into a pack, and `srne/asp_sh3` the inverter also sold as
SPI H3P. One register map has one profile, so a fix reaches every device that
uses it; the table below lists which products use which profile.

HelioDash looks for a profile in two places, the first match winning:

1. `profiles/<vendor>/<model>.yaml` (or `.yml`) next to the configuration
   file, for example `/etc/heliodash/profiles/acme/meter.yaml` or, in Docker,
   `data/heliodash/profiles/acme/meter.yaml`;
2. the profiles built into the binary.

So `profiles/eastron/sdm120.yaml` replaces the built-in `eastron/sdm120`.
Each part of a name uses `a-z`, `0-9`, `_` and `-`; paths are refused. The
file is read when the configuration is loaded or saved, so after editing a
profile on the disk, save the settings in the web panel to reload it. The panel
can also [add and change these files](PANEL.md#own-device-profiles) itself.

### Upgrading from v0.6

Before v0.7.0 a device named a driver, and profiles had no vendor. Such a
configuration is refused, and the message names the replacement; change it
by hand, or choose the model again in the web panel:

| Before v0.7.0 | Now |
|---|---|
| `driver: srne`, `profile: asp` (or no profile) | `profile: srne/asp` |
| `driver: srne`, `profile: asp_sh3` | `profile: srne/asp_sh3` |
| `driver: srne`, `profile: hesp_sh3` | `profile: srne/hesp_sh3` |
| `driver: modbus`, `profile: rfn_bms` | `profile: rfn/bms` |
| `driver: modbus`, `profile: seplos_bms_v3` | `profile: seplos/bms_v3` |
| `driver: modbus`, `profile: seplos_bms_v3_system` | `profile: seplos/bms_v3_system` |
| `driver: modbus`, `profile: eastron_sdm120` | `profile: eastron/sdm120` |
| `driver: modbus`, `profile: <name>` of your own | move `profiles/<name>.yaml` to `profiles/<vendor>/<name>.yaml`, then `profile: <vendor>/<name>` |

The SRNE entities keep their IDs and history. In Home Assistant the device
model changes from "SRNE Inverter" to the model of the profile, such as
"ASP". A storm charge session the `srne` driver left running is restored
through `srne/asp_sh3`.

### Built-in profiles

| Profile | Device | Notes |
|---|---|---|
| `srne/asp` | SRNE ASP and ASF single-phase off-grid inverters (48 V), which report their AC phase as phase C | Verified on two ASP48100S200-H that run independently, storm charge not yet. See [ASP.md](inverters/srne/ASP.md). |
| `srne/asp_sh3` | SRNE ASP SH3 three-phase off-grid inverters, also sold as SPI-8K/10K/12K-H3P | Verified on an SPI-12K-H3P, storm charge included; points added on single-phase units are not. |
| `srne/hesp` | SRNE HESP single-phase hybrid inverters, HESP48xxS100-H and HESP48xxS200-H | Read only. Not yet verified on hardware. SRNE does not say which phase these models report, so each AC value is the sum of phases A and C; a grid voltage near 460 V would mean that the inverter fills both: tell us. |
| `srne/hesp_sh3` | SRNE HESP SH3 hybrid three-phase inverters | Not yet verified on hardware. |
| `deye/sg_lp1` | Deye single-phase low-voltage hybrid inverters, SUN-xK-SG0xLP1; 9600 8N1 | Read only, basic points. The main values match on a SUN-8K-SG05LP1-EU-AM2-P, the battery power charging and discharging too. That inverter has no grid, so the grid's values and sign are not checked. For newer loggers see [DEVICES.md](DEVICES.md#newer-deye-loggers). |
| `deye/sg_lp3` | Deye three-phase low-voltage hybrid inverters, SUN-xK-SG0xLP3; 9600 8N1 | Read only, basic points. The sign of the grid power is assumed (positive when importing). Not yet verified on hardware; not for the high-voltage HP3 models, which scale the same registers differently. |
| `eastron/sdm120` | Eastron SDM120-Modbus single-phase meter at the grid connection | Not yet verified on hardware. |
| `jbd/bms` | JBD (Jiabaida) smart BMS with any number of cells, in its own protocol; usually 9600 8N1. Not the UP series | Read only, alone on its bus, see [Other protocols](#other-protocols). Not yet verified on hardware. |
| `jbd/bms_16s` | The same with 16 cells in series, and the voltage of each | Not yet verified on hardware. |
| `jk/pb` | JK (Jikong) BMS of the JK-PB series with 16 cells; holding registers, 115200 8N1, protocol "001 JK BMS RS485 Modbus" | Read only. Read on a JK-PB2A20P. For batteries that are linked to each other take `jk/pb_listen`: the first one polls the others on that line, and requests of HelioDash collide with its own. |
| `jk/pb_listen` | The same for linked batteries; 115200 8N1 on the line that links them | Read only, and only listens, see [Other protocols](#jk-batteries-by-listening). Written from a recording of two linked JK-PB2A20P and reads them; the values are not yet compared with JK's own app. |
| `pace/ascii` | PACE BMS with any number of cells in its ASCII protocol 2.5, over RS232 or RS485; 9600 8N1 | Read only, see [Other protocols](#other-protocols). Not yet verified on hardware. |
| `pace/ascii_16s` | The same with 16 cells in series and six temperatures, and the value of each | Not yet verified on hardware. |
| `pace/bms` | PACE BMS with 16 cells, sold in LiFePO4 packs of many brands; holding registers, 9600 8N1, RS485 protocol "PACE_MODBUS", set with the vendor's PbmsTools | Read only. Not yet verified on hardware; the registers are those of `rfn/bms` without the charge limits. For the BMS's ASCII protocol see `pace/ascii`. Several batteries are added one by one, each at the address of its DIP switches. If two show the same values, keep one, see [PACE](#pace). |
| `rfn/bms` | RFN BMS in GSL Energy LiFePO4 packs (GSL051100A, GSL-W-A16K); holding registers, 9600 8N1 | Verified on GSL Energy packs, one alone and a cluster. |
| `rfn/bms_battery` | One battery of a group with RFN BMSes; 9600 8N1 on the CAN/RS485 port of the first one | Read only, see [Other protocols](#rfn-batteries-one-by-one). Verified on two linked GSL051100A. |
| `rfn/bms_pack` | One battery of a group with RFN BMSes; 9600 8N1 on a free RS485A or RS485B port | Read only, see [Other protocols](#rfn-batteries-on-their-link). Verified on two linked GSL051100A while charging and discharging. |
| `sandisolar/offgrid` | SANDISOLAR SD-4862W single-phase off-grid inverter with a 48 V battery; input registers, 9600 8N1 | Read only, basic points. Not yet verified on hardware: it is written from a protocol document that names no maker, so compare the battery voltage first. The inverter answers only when its RS485 port is not set to talk to a BMS. |
| `seplos/bms_v3` | Seplos BMS V3 in the Seplos POLO L pack; input registers, 19200 8N1 | Verified on two POLO L packs over Bluetooth, while discharging. |
| `seplos/bms_v3_listen` | The same for linked packs; 19200 8N1 on the line that links them | Read only, and only listens, see [Other protocols](#seplos-packs-by-listening). Verified on two POLO L packs. |
| `voltronic/pi30` | Voltronic Axpert KS, MKS, MKS II, III and IV, V, HS, MS and MSX, PIP-GK and PIP-MK off-grid inverters, sold under many brands, in Voltronic's protocol 30 over USB or RS232; 2400 8N1 | Read only, alone on its bus, see [Other protocols](#other-protocols). Not yet verified on hardware. |
| `voltronic/pi30_king` | The same for the Axpert KING, whose charger priority has other values | Not yet verified on hardware. |
| `voltronic/pi30_max` | The same for the Axpert MAX and MAX II, with the second PV input where there is one | Not yet verified on hardware. |
| `voltronic/pi30_vm` | The same for the Axpert VM III and VM IV, with three more warnings | Not yet verified on hardware. |
| `seplos/bms_v3_system` | Combined data of a parallel group of Seplos BMS V3 packs (EIA and EIB blocks), read at address 0 over Bluetooth through an ESPHome proxy | 32-bit values low word first. Verified on two POLO L packs. |

Every SRNE profile but the read-only `srne/hesp` offers storm charge. No SRNE model has one of its own:
the profiles build it on timed utility charging, see
[Storm charge](#storm-charge).

The Deye profiles come from Deye's protocol documents alone. If you have such
an inverter, [test the connection](PANEL.md#testing-a-connection), compare the
values with the inverter's screen, above all the direction of the grid and
battery power, and report what you see in an issue, with the diagnostics file.

The SRNE profiles extend the abstract base `srne/base`, which holds the
write unlock, the threshold rules, the clock and the computed values they
share.

**Batteries are only read.** A profile of `kind: battery`, built in or your
own, cannot have writable points, `write_prepare`, `clock` or `grid_charge`:
the BMS protects the cells, and a wrong value there can do more harm than in
an inverter. Change its settings in the manufacturer's own app.

The BMS profiles set `kind: battery`, which the system view's custom battery
mode uses (see [DEVICES.md](DEVICES.md#battery-modes)). The two BMS types use
different baud rates, so they need separate buses unless you change one of
them.

## Starting a profile

A device close to one HelioDash knows can extend that profile, see
[Extending a profile](#extending-a-profile). Otherwise start from a copy of
a profile with its bases merged in:

```bash
heliodash profile export srne/asp_sh3 -o my_inverter.yaml
```

To see what a device answers at an address, use the
[register reader](PANEL.md#register-reader) of the web panel.

The web panel checks a profile before it saves it, see
[Own device profiles](PANEL.md#own-device-profiles). On the command line, check
a profile and see how it will be polled:

```bash
heliodash profile check my_inverter.yaml
```

```text
my_inverter.yaml: OK, SRNE ASP SH3, 99 points (45 canonical)
  fast poll: 10 reads
    holding 0x0100/3   3 points
    ...
```

A profile that extends another is checked with its base, which is looked up
first next to the file, then among the profiles HelioDash knows.

## File format

```yaml
schema: 2                     # required, the format version; 1 is read too
manufacturer: Acme            # required unless the base has it; shown in Home Assistant
model: PowerMeter 3000        # required unless the base has it
description: Optional text
kind: meter                   # inverter, battery, meter or other (default)
extends: base                 # optional, see "Extending a profile"
abstract: false               # true: only a base for other profiles
read_only: false              # true: takes every way to write out, the base's too
remove: []                    # points of the base this model does not have
defaults:                     # optional, for this file's points that do not set the field
  table: input                # holding (default) or input
  word_order: high-low        # for 2-register values; high-low is the default
  group: fast                 # fast or slow (default)
protocol: modbus              # what the device speaks, see "Other protocols"
max_read_words: 125           # see "Read planning"
max_read_gap: 0               # see "Read planning"
request_pause_ms: 0           # least time between requests, see "Read planning"
write_prepare: []             # see "Writes before every write"
write_rules: []               # see "Rules between settings"
write_conditions: []          # see "Settings that need a mode"
clock: {}                     # see "Clock"
grid_charge: {}               # see "Storm charge"
battery_full: {}              # see "Full battery"
group_members: {}             # see "Batteries of a group"
faults: []                    # see "Faults"
critical_fast: [grid_power]   # fast points read on every fast cycle; default all
points:
  - id: grid_power            # required: a-z, 0-9 and _
    name: Grid Power          # default: the id
    canonical: grid_power     # optional canonical metric, see METRICS.md
    address: 0x000C           # register address, decimal or 0x hex
    type: float32             # see "Types"; default uint16
    scale: 1                  # value = raw × scale + offset; default 1, may be negative
    offset: 0                 # added after scaling, e.g. -273.1 for 0.1 K
    precision: 0              # decimals shown
    unit: W
    device_class: power       # Home Assistant fields, all optional
    state_class: measurement
    icon: mdi:transmission-tower
    entity_category: diagnostic
    section: Grid             # web panel heading the point is shown under
```

Schema 1 files, written before v0.7.0, are read unchanged; `extends`,
`abstract`, `read_only`, `remove`, `protocol`, `max_read_words`, `write_prepare`, `write_rules`,
`write_conditions`, `clock`, `grid_charge`, `faults` and `compute` need `schema: 2`.

`section` groups the points under headings in the web panel's telemetry and
writable settings. Points without one are shown last, under "Other"; a
device whose points have no sections is shown without headings.

Unknown keys are errors, so a misspelt key is reported rather than ignored.

### Tables

| `table` | Function code | Writable |
|---|---|---|
| `holding` | 3, read holding registers | yes |
| `input` | 4, read input registers | no |

### Types

| `type` | Registers | Value |
|---|---|---|
| `uint16`, `int16` | 1 | integer × scale |
| `uint8_high`, `uint8_low` | 1 | the high or the low byte of the register, 0–255 × scale; read only |
| `uint32`, `int32` | 2 | integer × scale, in `word_order` |
| `float32` | 2 | IEEE 754 number × scale, in `word_order` |
| `string` | `count` | ASCII, two characters per register, high byte first; trailing NUL and spaces trimmed |
| `bitfield` | 1 or 2 | names of the set bits, from `bits`; `None` when no bit is set |
| `packed_time` | 1 | `HH:MM` from the high and low byte |
| `datetime` | 3 | SRNE clock format |

`count` is needed only for strings. A NaN or infinite `float32` is reported as
a read error.

```yaml
  - id: serial_number
    address: 0x0100
    type: string
    count: 8
  - id: faults
    address: 0x0200
    type: bitfield
    bits: {0: Overvoltage, 1: Undervoltage, 7: Overheat}
  - id: work_mode
    address: 0x0300
    enum: {0: Standby, 1: Grid, 2: Battery}
```

Set bits without a name are shown as `Bit N`.

### Writable points

```yaml
  - id: charge_current_limit
    address: 0xE00A
    scale: 0.1
    precision: 1
    unit: A
    writable: true
    min: 0
    max: 100
    step: 0.1
    entity: config
```

Only single `uint16`, `int16` or `packed_time` holding registers can be
written. A point with an `enum` becomes a select in Home Assistant, a
`packed_time` point a text entity that takes `HH:MM` (00:00-23:59, no
`min`/`max`/`step`), any other one a number. Every write is read back and
compared. `input_step` sets a coarser step for the panel and Home Assistant,
such as the inverter menu's 5 A, while writes still follow `step`.

`write_only: true` marks a command register that cannot be read back; with a
single `enum` entry it becomes a button, and `button_class` sets its device
class. In the web panel a `restart` button asks for the device's ID to be
typed before it writes.

`panel_only: true` keeps a write in the web panel: Home Assistant gets no
control for the point and HelioDash takes no MQTT command for it. Use it for
an action too risky for a dashboard button, such as a reset; the SRNE
driver does so for `reset_machine`.

`also_changes` lists the points the device itself changes along with a write to
this one. HelioDash reads them again right after the write, and the web panel
names them and asks before it writes:

```yaml
  - id: boost_charge_voltage
    writable: true
    also_changes: [float_charge_voltage, equalizing_charge_voltage]
```

### Points not every device has

`optional: true` marks a point that only some models of a profile have. A device
that refuses it (Modbus exception 1 or 2, or a refusal in another protocol) is
not at fault: HelioDash leaves the point out, without an entity in Home
Assistant, and asks again after an hour. A device that does not answer at all
is still an error, and so is a refusal once the point has been read. Optional
points are read apart from others and cannot be written.

### Writes before every write

Some devices take a write only after an unlock command. `write_prepare` lists
writes HelioDash sends, in order, before every write:

```yaml
write_prepare:
  - address: 0xE203           # register written with function 6
    value: 0
    timeout_ms: 500           # wait at most this long for the answer; default the bus timeout
    delay_ms: 100             # pause after the write; default none
    accept: [exception_5, timeout]   # outcomes not logged as failures
```

A failed step is logged and the write goes on: the write itself reports
whether the device took it. `accept` lists the failures that are expected,
`exception_<code>` for a Modbus exception and `timeout` for no answer, so they
are not logged as failures; the SRNE unlock is acknowledged with exception 5
on some firmware and gets no answer through some gateways. `timeout_ms` and
`delay_ms` are at most 5000.

### Rules between settings

`write_rules` keeps settings in the order the device expects. A write that
would break a rule is refused before it is sent, with the other setting's
value in the message:

```yaml
write_rules:
  - [boost_return_voltage, "<", float_charge_voltage]
  - [float_charge_voltage, "<=", boost_charge_voltage]
  - [battery_discharge_cutoff_soc, "<", battery_low_soc_alarm, {gap: 5}]
```

- Write each pair in ascending order, with `<` or `<=`. `gap` is in the
  points' units; with a gap, the first point plus the gap must not exceed
  the second.
- A rule is checked when either of its points is written, against the
  current value of the other one, from the last poll or read for the check.
- Both points must be readable `uint16` or `int16` points with the same
  `scale` and `offset`, and a `gap` must be a whole number of steps.
- A profile that extends another takes its rules unless it sets
  `write_rules`, which then replaces the whole list.

### Settings that need a mode

Some devices take a setting only in some modes, and drop the write without
an answer in the others. `write_conditions` refuses such writes at once,
with a message, instead of waiting out the timeout:

```yaml
write_conditions:
  - points: [battery_discharge_cutoff_soc, battery_low_soc_alarm]
    require: {point: bms_communication_enable, not: [0]}
    message: SOC settings work only with BMS communication
```

- `require` holds when the raw value of its point is one of `in`, or none
  of `not`; give one of the two. Its point must be a holding register of one
  word.
- The refusal names the mode, by its label when the point has `enum`:
  "battery_low_soc_alarm: SOC settings work only with BMS communication
  (bms_communication_enable is Disabled)".
- Conditions are checked before `write_rules`. A profile that extends
  another takes its conditions unless it sets `write_conditions`.

### Canonical metrics and derived values

A point that sets `canonical` must use the metric's unit and sign convention,
see [METRICS.md](METRICS.md). Convert with `scale`; for example `scale: -1`
when a meter reports export as positive.

A `synthetic: true` point has no register. It gets its value in one of three
ways. It may map to a metric HelioDash derives from canonical inputs, such as
`pv_power` (sum of the PV strings), `grid_power` and `load_power` (sums of the
phases) or `battery_power`:

```yaml
  - id: pv_power
    name: PV Power
    canonical: pv_power
    synthetic: true
    unit: W
```

It may have a `compute` block, see [Computed values](#computed-values), or
be the `drift_point` of the [clock](#clock).

### Computed values

`compute` gives a synthetic point a value from other points of the device.
There are three forms and no expressions:

```yaml
  # The sum of points, reported only when every one is known.
  - id: today_grid_import_energy
    synthetic: true
    unit: kWh
    precision: 1
    compute:
      sum: [today_energy_import, today_battery_grid_charge_energy]

  # The product of points and lookups, times an optional scale. A lookup maps
  # the raw value of a point, such as an enum key, to a number; a value it
  # does not list gives no result.
  - id: battery_charge_energy_total_estimate
    synthetic: true
    unit: kWh
    precision: 1
    compute:
      product:
        - total_battery_charge_ah
        - lookup:
            point: battery_type
            values: {4: 44.8, 5: 48, 6: 51.2}
      scale: 0.001            # Ah x V = Wh, shown in kWh

  # On a change of a point to a value: the time, or another point's value.
  - id: last_switch_to_grid_at
    synthetic: true
    device_class: timestamp
    compute:
      on_change: {point: machine_state, to: AC Power Operation, record: time}
  - id: last_switch_to_grid_soc
    synthetic: true
    unit: "%"
    compute:
      on_change: {point: machine_state, to: AC Power Operation, record: battery_soc}
```

- Inputs are points read from the device, not other synthetic points.
  `sum`, `product` and a recorded point need numeric points; a lookup takes
  any point.
- A value takes the time of the newest input it was computed from.
- `on_change` records a change only after it has seen the point once, so a
  restart does not count as a switch; until the first change the point has
  no value. `to` is the rendered value, and for an enum it must be one of
  its labels.
- The result is rendered with the point's `precision`.

### Clock

A device whose clock HelioDash can read and set names its clock point:

```yaml
clock:
  point: inverter_clock             # a datetime point in holding registers
  drift_point: inverter_clock_drift # optional synthetic point, seconds ahead of HelioDash
  max_sync_offset: 15m              # optional, default 15m
```

The device then offers the `clock` feature: the panel's clock controls, the
Home Assistant sync button and the drift sensor, as described in
[DEVICES.md](DEVICES.md#storm-charge-and-the-clock). A sync refuses a clock
further off than `max_sync_offset`, which usually means a different time
zone, not drift. `datetime` is the SRNE clock layout; other layouts would be
new point types.

### Full battery

A device that tells when it has charged the battery full names the enum
point and its values that say so:

```yaml
battery_full:
  point: charge_state               # an enum point
  values: [Float Charge, Full]      # its values for a full battery
```

The ampere-hour counter (see
[DEVICES.md](DEVICES.md#ampere-hour-counter)) holds the count at full while
a device on the system battery reports one of these values. The SRNE
profiles set it to the float stage and Full of `charge_state`.

### Batteries of a group

A profile that reads a parallel group as one battery can say how to read its
batteries one by one:

```yaml
group_members:
  profile: seplos/bms_v3   # the profile of each battery
  count: pack_count        # the point with their number
  first_slave: 1           # address of the first, the others follow; default 1
```

With `count`, Settings offers "Add the group's batteries" on the group's card, see
[DEVICES.md](DEVICES.md#batteries-inside-a-group). Without it, as in `rfn/bms`,
they are added by hand.

Only a device with `group_members` can be chosen as a battery group, and only
for batteries with the profile it names.

### Faults

Devices that report their own faults name the points in `faults`, for the
[events](HISTORY.md#device-faults-and-silences):

```yaml
faults:
  - point: fault_code_1                     # any value other than 0 is a fault
  - {point: bms_status, bits: [0, 4]}       # only these bits of a bitfield are
```

A profile that sets `faults` replaces its base's list. Leave out what a
device reports in normal work, such as a battery's overvoltage protection at
a full charge.

### Storm charge

Storm charge charges the battery from the grid to a target state of charge
and then restores the device's settings (see the storm charge section of the
[device guide](DEVICES.md#storm-charge-and-the-clock)). The procedure is HelioDash's; `grid_charge` names
the points and values it uses:

```yaml
grid_charge:
  target_soc: battery_charge_cutoff_soc     # writable: charge to this SOC
  current: mains_charge_current_limit       # writable: grid charge current, A
  current_limit: maximum_charge_current     # optional: what the BMS allows now
  schedule:                                 # optional block that enables grid charging
    address: 0xE026
    words: 7
    values: [0x0001, 0x173B, 0x0001, 0x173B, 0x0001, 0x173B, 1]
    points: [timed_charge_slot_1_start, timed_charge_slot_1_end, ...]
  grid_check:                               # when the grid is usable
    voltage: {points: [grid_voltage_phase_a, grid_voltage_phase_b, grid_voltage_phase_c], min: 170, max: 280}
    frequency: {point: grid_frequency, min: 45, max: 65}
  faults: [fault_code_1, fault_code_2]      # a value other than 0 stops a session
  target_soc_requires: {point: bms_communication_enable, not: [0]}   # optional
  settings:                                 # optional: changed for the session
    - {point: timed_utility_charging, value: 0, when: [1], pause_ms: 2000}
    - {point: charger_source_priority, value: 2, when: [0, 3]}
  voltage_target:                           # optional: stop at a voltage in some modes
    when: {point: bms_communication_enable, in: [0]}
    reach: boost_charge_voltage
    margin: 0.2
    hold_minutes: 5
```

- A session reads the current target, current and schedule, writes the
  target, the current, `settings` and `schedule.values`, and at the end
  writes back the schedule, `settings`, the current and the target, in that
  order.
- `target_soc_requires`, a condition as in `write_conditions`, says when
  the device takes the target SOC. When it does not hold, the target is
  neither written nor restored, and HelioDash alone stops the session when
  the battery reaches the target.
- `voltage_target` replaces the target SOC while `when` holds, for modes
  where the SOC follows the voltage and jumps with the charge, as without
  BMS communication. The session then starts whatever the SOC, and stops
  once the battery voltage has stayed at or above the value of `reach`, a
  point in V, less `margin` volts, for `hold_minutes`; a dip below starts the
  hold again. The panel shows the voltage and the time held. When BMSes or
  the ampere-hour counter measure the SOC, a target below 100% ends the
  session too, see the [device guide](DEVICES.md#storm-charge-and-the-clock).
- Each of `settings` is set to `value` for the session when its raw value is
  one of `when`, such as a charging priority that keeps the grid from
  charging; it is left alone otherwise. At the end it is written back when
  it differs from the value read at the start.
- `settings` are applied in order and restored in reverse. `pause_ms`, at
  most 10000, waits after a setting is applied and before it is restored,
  for the device to take a change before the next one: time slots turned off
  before the operating mode changes, and turned back on after it is back.
- `schedule` and `settings` can each do the work: a profile may enable a
  timed charge window, or switch the device's own modes, as `srne/asp` does.
- The last word of the schedule enables it: it is written first when it
  turns the schedule off and last when it turns it on, and each word is
  written on its own.
- While a session runs, the panel and Home Assistant cannot change the
  target, the current, the schedule's `points` or `settings`.
- The device then offers the `storm_charge` feature, and only a device whose
  profile has `grid_charge` can charge from the grid.
- The recovery file next to the configuration keeps the captured settings,
  so a session cut short by a restart is finished or undone afterwards, as
  long as the device's profile still has `grid_charge`.
- HelioDash caps the requested current at 120 A on every device, and at
  `current_limit` when that point has a value.

## Extending a profile

A profile can start from another one and change only what differs:

```yaml
# profiles/acme/meter_pro.yaml
schema: 2
extends: meter                # acme/meter; another vendor's needs vendor/model
model: Meter Pro
remove: [legacy_status]       # points of the base this model does not have
points:
  - id: grid_power            # replaces the base's grid_power whole
    address: 0x0010
    type: float32
    unit: W
    canonical: grid_power
  - id: grid_frequency        # a point the base does not have
    address: 0x0046
    type: float32
    unit: Hz
```

- The base's points come first. A point with the ID of a base point replaces
  it whole; the others are added. `remove` drops base points by ID, and an ID
  the base does not have is an error, so that a typo is not silent.
- `manufacturer`, `model`, `description`, `kind`, `protocol`, `max_read_words`,
  `max_read_gap`, `request_pause_ms`, `critical_fast`, `write_prepare`, `write_rules`, `clock`
  and `grid_charge` are taken from the base unless the profile sets them,
  and replaced whole when it does. `defaults` apply only to the points of the file that
  sets them.
- A base may extend another; a cycle is an error.
- `abstract: true` marks a profile that is only a base: it is not offered
  for devices. `srne/base` is one.
- A profile of your own may extend a built-in one.

A brand that wants its own name in Home Assistant needs only:

```yaml
# profiles/gsl/gsl051100a.yaml
schema: 2
extends: rfn/bms
manufacturer: GSL Energy
model: GSL051100A
```

## Read planning

HelioDash reads neighbouring points in one request, up to 125 registers, and
reads the `holding` and `input` tables separately. `max_read_words` lowers the
limit for devices that answer fewer registers per read: the SRNE protocol
answers at most 32. By default only points
that touch or overlap are merged, because many devices reject reads of unused
addresses.

If your device answers such reads, set `max_read_gap` to the number of unused
registers one request may span. `heliodash profile check` shows the resulting
reads.

Some documents ask for a rest between requests. `request_pause_ms`, up to 5000,
is the least time from the end of one exchange on the bus, with any device, to
the next request to this one. The other devices on the bus wait while it is
read, so keep the number of reads low.

## Other protocols

### JBD

`protocol: jbd` is for a smart BMS of JBD (Jiabaida), which does not speak
Modbus. HelioDash reads it in its own protocol and lays the answers out as
holding registers, at addresses of its own:

| Address | Type | Value |
|---|---|---|
| `0x0300` | `uint16` | voltage, 0.01 V |
| `0x0301` | `int32` | current, 0.01 A, positive while charging |
| `0x0303` | `uint32` | remaining capacity, 0.01 Ah |
| `0x0305` | `uint32` | nominal capacity, 0.01 Ah |
| `0x0307` | `uint16` | cycles |
| `0x0308` | `bitfield` | protections that have tripped |
| `0x0309` | `uint16` | state of charge, % |
| `0x030A` | `bitfield` | bit 0 charge and bit 1 discharge MOSFET on |
| `0x030B`, `0x030C` | `uint16` | number of cells, of temperature probes |
| `0x0320`, `0x0321` | `int16` | highest and lowest temperature, 0.1 °C |
| `0x0322`… | `int16` | each probe, 0.1 °C |
| `0x0400`, `0x0401` | `uint16` | highest and lowest cell voltage, mV |
| `0x0402`… | `uint16` | each cell, mV |

- Such a profile only reads: writable points, `write_prepare`, `clock` and
  `grid_charge` are refused.
- The bus is a serial port (`rtu`), a transparent TCP gateway
  (`rtu_over_tcp`) or Bluetooth (`esphome_ble`, `bluez_ble`), not a Modbus TCP
  gateway. Over Bluetooth the characteristics are `ff01` and `ff02` unless the
  bus names others. A BMS whose Bluetooth asks for a password is not supported.
- The BMS has no address, so it has to be the only device on its bus. The
  slave ID does not matter.
- Points for cells or probes the BMS does not have fail to read, together with
  the neighbours in the same request.

### JK batteries by listening

`protocol: jk_listen` is for JK-PB batteries that are linked to each other over
RS485. The first one, whose DIP switches are at 0, asks addresses 1 to 15 in
turn, a round in some 4 s, and every battery puts its whole state on the line,
the first one too. HelioDash sends nothing there and lays each state out as
the holding registers of Jikong's document, `0x1200` to `0x12BE`, as the BMS
itself does over Modbus. The document counts bytes, so a 32-bit value takes
two registers and every point is a read of its own.

- Such a profile only reads, as with JBD.
- The bus is a serial port (`rtu`) or a transparent TCP gateway
  (`rtu_over_tcp`), 115200 8N1. Nothing on it may be a device that HelioDash
  asks.
- The slave ID is the address of the DIP switches: 0 for the first battery,
  which no other profile on a wire may have, then 1 to 15.
- After a start the first values take up to 6 s. A battery not heard for 13 s
  does not answer; the others are not affected.

### Seplos packs by listening

`protocol: seplos_listen` is for Seplos BMS V3 packs that are linked to each
other over RS485. The first pack asks the others for the blocks PIA (`0x1000`)
and PIB (`0x1100`) in plain Modbus RTU, five rounds a second in a pair, and puts
its own two blocks on the line as well, as answers that nobody asked for. So
every pack is heard, and HelioDash sends nothing there: its requests would meet
those of the first pack. The values are laid out as the input registers of
`seplos/bms_v3`.

- Such a profile only reads, as with JBD, and its points say `table: input`.
- The bus is a serial port (`rtu`) or a transparent TCP gateway
  (`rtu_over_tcp`) with its Modbus mode off, 19200 8N1, with a cable in a free
  RS485 port of a pack. On a POLO L pins 1 and 8 are B, 2 and 7 are A. The
  CAN/RS485 port gave no answer on a POLO L.
- The slave ID is the address of the pack: 1 for the first one, 2 for the second.
- The combined values of the group, `seplos/bms_v3_system`, are not on this line:
  they are read over Bluetooth. Join the packs into a
  [group computed by HelioDash](DEVICES.md#a-group-computed-by-heliodash). Do not
  add the Bluetooth group and its packs by listening side by side, or the
  station counts the capacity twice.
- After a start the first values take up to 3 s. A pack not heard for 5 s does
  not answer; the others are not affected.

### RFN batteries one by one

`protocol: rfn` asks each battery of a group with RFN BMSes, such as GSL
Energy's, through the CAN/RS485 port of the first one. Over Modbus (`rfn/bms`)
that port gives the group only, at every address. It also takes the requests
that the batteries send each other, and answers them for the battery whose
address they name: for its values, and for the limits of its current. HelioDash
sends nothing else. The answers are laid out as the registers of `rfn/bms`.

- Such a profile only reads, as with JBD.
- The bus is a serial port (`rtu`) or a transparent TCP gateway
  (`rtu_over_tcp`), 9600 8N1, its Modbus mode off. It cannot be shared with
  `rfn/bms`, which is another protocol: of the two, one has the port.
- The slave ID is the address of the DIP switches: 0 for the first battery, 1 for
  the second.
- The warnings, the protections and the state of the BMS are not read: what their
  bits mean is not known.
- A new connection is listened to for 1.5 s first. On the line that links the
  batteries nothing is sent, as requests would meet those of the first battery.
- Join the batteries into a
  [group computed by HelioDash](DEVICES.md#a-group-computed-by-heliodash).

```yaml
buses:
  - {id: gsl, port: "tcp://10.0.0.5:8004", network_protocol: rtu_over_tcp, baud_rate: 9600}
devices:
  - {id: gsl, name: GSL, profile: heliodash/battery_group}
  - {id: gsl_1, name: GSL 1, bus: gsl, slave_id: 0, profile: rfn/bms_battery, part_of: gsl}
  - {id: gsl_2, name: GSL 2, bus: gsl, slave_id: 1, profile: rfn/bms_battery, part_of: gsl}
```

### RFN batteries on their link

`protocol: rfn_link` is for a group of batteries with RFN BMSes, such as GSL
Energy's. Over `rfn/bms` the first battery answers for the group: with the sums
of the charge and the current, and with the means of the cells, the temperatures
and the cycles. In a pair, a cell that is 40 mV low shows as 20 mV there.

On the line that links the batteries the first one asks the others in turn, a
round in some 5 s, and HelioDash hears what they answer. The first battery does
not speak of itself until it is asked, so HelioDash sends it one request a
minute, the one for values that it sends to the others. It goes into a pause of
the line, which HelioDash first measures for a round; without a pause of 0.3 s
nothing is sent. After no answer it is tried once more. Nothing else is ever sent
there. The values are laid out as the registers of `rfn/bms`.

- Such a profile only reads, as with JBD.
- The bus is a serial port (`rtu`) or a transparent TCP gateway
  (`rtu_over_tcp`), 9600 8N1, with a cable in a free RS485A or RS485B port of any
  battery of the group. The CAN/RS485 port stays for `rfn/bms`, on another bus,
  or for an inverter.
  Two wires do: on a GSL051100A pins 1 and 8 are B, 2 and 7 are A. The gateway's
  channel must pass all bytes on, with its Modbus mode off, and its terminating
  resistor is not needed on a short line.
- The slave ID is the address of the DIP switches: 0 for the first battery, 1 for
  the second.
- The warnings, the protections and the state of the BMS are not read: what their
  bits mean is not known.
- After a start the first values take up to 7 s, those of the first battery up to
  12 s. A battery not heard for 16 s does not answer.

```yaml
buses:
  - {id: gsl, port: "tcp://10.0.0.5:8004", network_protocol: modbus_tcp, baud_rate: 9600}
  - {id: gsl_link, port: /dev/ttyUSB0, baud_rate: 9600}
devices:
  - {id: gsl, name: GSL, bus: gsl, slave_id: 1, profile: rfn/bms}
  - {id: gsl_1, name: GSL 1, bus: gsl_link, slave_id: 0, profile: rfn/bms_pack, part_of: gsl}
  - {id: gsl_2, name: GSL 2, bus: gsl_link, slave_id: 1, profile: rfn/bms_pack, part_of: gsl}
```

### PACE

`protocol: pace` is for a PACE BMS in its own protocol of ASCII frames,
version 2.5, which its RS232 port speaks and, unless set to another protocol,
the RS485 one. Version 2.0, of Pylontech, Seplos V2 and others, is not
supported. The answers are laid out as holding registers:

| Address | Type | Value |
|---|---|---|
| `0x4200` | `uint16` | voltage, mV |
| `0x4201` | `int16` | current, 0.01 A, positive while charging |
| `0x4202` | `uint16` | state of charge, %; HelioDash works it out from the capacities |
| `0x4203`, `0x4204`, `0x4205` | `uint16` | remaining, full and design capacity, 0.01 Ah |
| `0x4206` | `uint16` | cycles |
| `0x4207`, `0x4208` | `uint16` | number of cells, of temperatures |
| `0x4209`, `0x420A` | `int16` | highest and lowest temperature of the cells, 0.1 °C |
| `0x4210`, `0x4211` | `int16` | temperature of the MOSFETs, of the surroundings; only with six temperatures |
| `0x4220`… | `int16` | each temperature, 0.1 °C |
| `0x4240`, `0x4241` | `uint16` | highest and lowest cell voltage, mV |
| `0x4242`… | `uint16` | each cell, mV |
| `0x4400`, `0x4401` | `bitfield` | protections, warnings |
| `0x4402`, `0x4403` | `bitfield` | switches, faults |
| `0x4404` | `bitfield` | cells being balanced |

- Such a profile only reads, as with JBD.
- The bus is a serial port (`rtu`) or a transparent TCP gateway
  (`rtu_over_tcp`), 9600 8N1, not a Modbus TCP gateway or Bluetooth. The RS232
  port has RS232 levels: it needs an RS232 adapter, not a TTL or RS485 one.
- The slave ID is the number of the battery, as its DIP switches set it.
  HelioDash asks the battery itself, as on RS485, and then the master, number
  1, as on RS232, where the master tells of the others. Number 1 also finds a
  battery on its own, whose switches are at 0.
- Several batteries on one bus are several devices. A bus carries one
  protocol, so a Modbus device needs another.
- Compare linked batteries after you add them, here and with `pace/bms`: if two
  always show the same charge, current and cycles, each answers for the whole
  group. Keep only one of them, or HelioDash counts the group twice. PACE's
  documents say that each battery answers for itself, and so does RFN's, yet a
  linked pair with RFN BMSes gives the values of the group at both addresses.
  Linked PACE batteries were not tried. The RFN pair answers this protocol too,
  at address 0, again with the group for both, and without its capacities: use
  the `rfn` profiles there.

### PI30

`protocol: pi30` is for an off-grid inverter of Voltronic Power that speaks its
protocol 30, such as an Axpert. HelioDash sends only its inquiries and lays the
answers out as holding registers:

| Address | Type | Value |
|---|---|---|
| `0x1000`, `0x1001` | `uint16` | grid voltage, 0.1 V, and frequency, 0.1 Hz |
| `0x1002`, `0x1003` | `uint16` | output voltage, 0.1 V, and frequency, 0.1 Hz |
| `0x1004`, `0x1005`, `0x1006` | `uint16` | load, VA, W and % |
| `0x1007` | `uint16` | bus voltage, V |
| `0x1008` | `uint16` | battery voltage, 0.01 V |
| `0x1009` | `int16` | battery current, 0.1 A, positive while discharging; HelioDash takes the charge current from the discharge current |
| `0x100A` | `uint16` | state of charge, % |
| `0x100B` | `int16` | temperature of the heat sink, °C |
| `0x100C`, `0x100D` | `uint16` | PV voltage, 0.1 V, and current, 0.1 A |
| `0x100E` | `uint16` | PV power, W; where the inverter does not tell it, the PV current times the battery voltage at the solar charger |
| `0x100F`, `0x1010` | `uint16` | charge and discharge current, 0.1 A |
| `0x1011` | `bitfield` | status: charging from the grid, from PV, charging, load on (bit 4) |
| `0x1012` | `uint16` | PV power fed to the grid, W; 0 where the inverter does not tell it |
| `0x1100`, `0x1101`, `0x1102` | `uint16` | second PV input: voltage, 0.1 V, current, 0.1 A, power, W |
| `0x2000`–`0x2004` | `uint16` | rated voltage, 0.1 V, frequency, 0.1 Hz, power, VA and W, battery voltage, 0.1 V |
| `0x2005` | `uint16` | battery type |
| `0x2006`, `0x2007` | `uint16` | voltage to go back to the grid, to the battery, 0.1 V |
| `0x2008`, `0x2009`, `0x200A` | `uint16` | cut-off, bulk and float voltage, 0.1 V |
| `0x200B`, `0x200C` | `uint16` | greatest charge current from the grid, in all, A |
| `0x200D`–`0x2010` | `uint16` | input range, output priority, charger priority, output mode |
| `0x3000` | `uint16` | mode, the ASCII code of its letter |
| `0x4000`, `0x4001` | `bitfield` | warnings and faults, bits a0–a15 and a16–a30 |
| `0x4002` | `bitfield` | warnings a33–a35 in bits 1–3, only of the VM III and VM IV: elsewhere they mean something else |
| `0x5000`, `0x5100` | `uint32`, high-low | energy from PV and to the load since the first day, Wh; newer models only |

- Such a profile only reads, as with JBD.
- The bus is the inverter's USB port or its RS232 one, 2400 8N1, over an RS232
  adapter (`rtu`) or a transparent TCP gateway (`rtu_over_tcp`), not a Modbus
  TCP gateway.
- The USB port is a HID device, not a serial port: on Linux `/dev/hidraw0` or
  another number, with `network_protocol: rtu`. The baud rate does not matter.
  A container needs it passed on (`--device /dev/hidraw0`), and a user other
  than root needs access to it. The number may change when the cable is plugged
  in again; a udev rule gives it a name that stays:

  ```text
  SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0665", ATTRS{idProduct}=="5161", MODE="0660", SYMLINK+="voltronic"
  ```

  Pass it to a container as `--device /dev/voltronic:/dev/hidraw0`. The Home
  Assistant add-on and HelioDash on Windows cannot reach it yet: use RS232 there.
- The inverter has no address, so it has to be the only device on its bus. The
  slave ID does not matter. Parallel inverters each need a cable.
- The protocol does not tell the power taken from the grid.

## Current limits

- Storm charge treats the device's Modbus connection status as its
  connection, and caps the current at 120 A whatever the profile.
- The Home Assistant dashboard's configuration section lists SRNE settings.
