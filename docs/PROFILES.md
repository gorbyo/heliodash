# Modbus profiles

The `modbus` driver reads a device described entirely by a YAML profile: no Go
code is needed for a new device whose data is plain Modbus registers. Use it
for meters, BMSes and inverters whose register map you know.

A profile describes data points only. Device-specific behaviour, such as unlock
commands before writes, rules that span several settings, clock control or
storm charge, needs a driver written in Go (see [DRIVERS.md](DRIVERS.md)).

## Selecting a profile

```yaml
devices:
  - id: meter
    name: Grid meter
    bus: main
    slave_id: 2
    driver: modbus
    profile: eastron_sdm120   # profile name, without .yaml
```

In the web panel, choose the driver and profile of each device under
Settings. A meter usually shares the RS485 line of the inverter: give it its
own slave ID on the same bus (see [DEVICES.md](DEVICES.md)).

HelioDash looks for a profile in two places, the first match winning:

1. `profiles/<name>.yaml` (or `.yml`) next to the configuration file, for
   example `/etc/heliodash/profiles` or, in Docker, `data/heliodash/profiles`;
2. the profiles built into the binary.

Names may use `a-z`, `0-9`, `_`, `-` and `.`; paths are refused. The file is
read when the configuration is loaded or saved, so after editing a profile,
save the settings in the web panel to reload it.

### Built-in profiles

| Profile | Device | Notes |
|---|---|---|
| `eastron_sdm120` | Eastron SDM120-Modbus single-phase meter at the grid connection | Not yet verified on hardware. |
| `rfn_bms` | RFN BMS in GSL Energy LiFePO4 packs (GSL051100A, GSL-W-A16K); holding registers, 9600 8N1 | Verified on GSL Energy packs, one alone and a cluster. |
| `seplos_bms_v3` | Seplos BMS V3 in the Seplos POLO L pack; input registers, 19200 8N1 | Current sign assumed (positive while charging on the BMS). Not yet verified on hardware. |
| `seplos_bms_v3_system` | Combined data of a parallel group of Seplos BMS V3 packs (EIA and EIB blocks), read at address 0 over Bluetooth through an ESPHome proxy | 32-bit values low word first. Verified on two POLO L packs. |

The BMS profiles set `kind: battery`, which the system view's custom battery
mode uses (see [DEVICES.md](DEVICES.md#battery-modes)). The two BMS types use
different baud rates, so they need separate buses unless you change one of
them.

## Starting a profile

Export the points of an existing driver as a starting point:

```bash
heliodash profile export -driver srne -profile asp_sh3 -o my_inverter.yaml
```

Check a profile and see how it will be polled before using it:

```bash
heliodash profile check my_inverter.yaml
```

```text
my_inverter.yaml: OK, SRNE SRNE Inverter, 94 points (42 canonical)
  fast poll: 10 reads
    holding 0x0100/3   3 points
    ...
```

An exported SRNE profile polls the same registers as the `srne` driver, but
without the driver's behaviour: writes are not unlocked, so the inverter
rejects them, and there is no clock or storm charge.

## File format

```yaml
schema: 1                     # required, the format version
manufacturer: Acme            # required, shown in Home Assistant
model: PowerMeter 3000        # required
description: Optional text
kind: meter                   # inverter, battery, meter or other (default)
defaults:                     # optional, for points that do not set the field
  table: input                # holding (default) or input
  word_order: high-low        # for 2-register values; high-low is the default
  group: fast                 # fast or slow (default)
max_read_gap: 0               # see "Read planning"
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

### Canonical metrics and derived values

A point that sets `canonical` must use the metric's unit and sign convention,
see [METRICS.md](METRICS.md). Convert with `scale`; for example `scale: -1`
when a meter reports export as positive.

A `synthetic: true` point has no register: HelioDash computes it from canonical
inputs. It must map to a metric HelioDash can derive, such as `pv_power` (sum
of the PV strings), `grid_power` and `load_power` (sums of the phases) or
`battery_power`:

```yaml
  - id: pv_power
    name: PV Power
    canonical: pv_power
    synthetic: true
    unit: W
```

## Read planning

HelioDash reads neighbouring points in one request, up to 125 registers, and
reads the `holding` and `input` tables separately. By default only points
that touch or overlap are merged, because many devices reject reads of unused
addresses.

If your device answers such reads, set `max_read_gap` to the number of unused
registers one request may span. `heliodash profile check` shows the resulting
reads.
