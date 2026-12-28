# SRNE ASP family: ASF, ASP and ASP SH3 (SPI H3P)

The SRNE ASF and ASP off-grid inverters, single-phase and three-phase, all
speak the three-phase register map of the
[SRNE Modbus protocol](../../reference/README.md) (V2.07) and run
a 48 V battery. HelioDash reads them with two profiles, which extend `srne/base`:

| Profile | Models |
|---|---|
| `srne/asp` | single-phase ASF and ASP |
| `srne/asp_sh3` | three-phase ASP SH3, sold also as SPI H3P |

```yaml
devices:
  - id: inverter
    bus: main
    slave_id: 1
    profile: srne/asp      # srne/asp_sh3 for a three-phase unit
```

The profile names of srne-inverter-to-mqtt (`single_phase`, `three_phase`,
`spi_h3p` and their variants) are not accepted: use `srne/asp` or `srne/asp_sh3`. Home
Assistant entities keep their IDs when the profile changes: they come from the
device ID and the point ID, not from the profile.

The HESP hybrid inverters have their own profiles, `srne/hesp` for one phase
and `srne/hesp_sh3` for three, and are not covered here.

## Models

| Model | Phases | Rated power | Hybrid charge max | Utility charge max | Profile | Checked on hardware |
|---|---|---|---|---|---|---|
| ASF4880S180-H | 1 | 8 kW | 180 A | 100 A | `srne/asp` | no |
| ASF48100S200-H | 1 | 10 kW | 200 A | 120 A | `srne/asp` | no |
| ASP4880S180-H | 1 | 8 kW | 180 A | 100 A | `srne/asp` | no |
| ASP48100S200-H | 1 | 10 kW | 200 A | 120 A | `srne/asp` | yes, two units, firmware 8.18 |
| ASP48120S200-H | 1 | 12 kW | 200 A | 120 A | `srne/asp` | no; new in manual V1.9 |
| ASP4880SH3 = SPI-8K-H3P | 3 | 8 kW | 180 A | 100 A | `srne/asp_sh3` | no |
| ASP48100SH3 = SPI-10K-H3P | 3 | 10 kW | 220 A | 120 A | `srne/asp_sh3` | no |
| ASP48120SH3 = SPI-12K-H3P | 3 | 12 kW | 260 A | 120 A | `srne/asp_sh3` | yes, as SPI-12K-H3P (`srne-002`, in srne-inverter-to-mqtt) |

The charge currents are the setting ranges of menu items [07] and [28]. The
ASP V1.9 datasheet gives 150 A for utility charging, but its menu item [28]
stops at 120 A, and so does the profile. ASP V1.6 gave 220 A of hybrid
charging for the 10 kW model; V1.9 gives 200 A, which the profile follows.
The menu sets these currents in 5 A steps: the panel and Home Assistant
offer the same, while Modbus writes may still take 0.1 A steps, from 0 A.

### ASP SH3 and SPI H3P

The SPI-8K/10K/12K-H3P is the ASP SH3 under another name. Their manuals
(SPI H3P V1.0,
[ASP SH3 V1.4](https://www.srnesolar.com/userfiles/files/2026/01/05/SRNE_ASP%20series_EU_Three-phase_8-12kW_All-in-one%20solar%20charge%20Inverter_Usermanual_V1(1).pdf))
have the same chapters, and their datasheets match line by line: power,
peak power, six in parallel, two MPPT inputs of 22 A and 800 V, charge
currents, 620 × 445 × 130 mm, 27 kg, under 130 W self-consumption. Both set
the battery voltages in 0.4 V steps for 48 V and offer SUB as output priority.

List another brand's model here only with a manual or a live check that shows
it is the same hardware.

## What the profiles share

- **Battery voltage settings** are expressed in the protocol for a 12 V
  battery; both profiles scale them for 48 V (×0.4), so a raw value of 138
  reads 55.2 V.
- **Output source priority** (`0xE204`) also offers 3, SUB (Solar, Utility,
  Battery), which both manuals list although the protocol table stops at SBU.
- **PV inputs.** Both models have two MPPT inputs. The profiles read
  `pv1_voltage`, `pv1_current`, `pv1_power` (`0x0107`-`0x0109`) and
  `pv2_voltage`, `pv2_current`, `pv2_power` (`0x010F`-`0x0111`), and compute
  `pv_power` as their sum. See [PV inputs](#pv-inputs) for why the inverter's
  own total is not used.
- **Grid power is positive while importing.** On the ASP SH3 the phase
  registers `0x023A`-`0x023C` follow the protocol, confirmed during storm
  charge: positive on all three phases while the battery charged from the
  utility. `grid_power` is their sum. On the single-phase ASP, phase C
  (`0x023C`) is also positive while importing, unlike the protocol table: a
  unit charging its battery from the grid read +4849 W.
- **Battery current is positive while discharging**, confirmed on the ASP SH3.
- **The inverter clock**, see [Inverter clock](#inverter-clock).
- **Reads.** The firmware does not answer a read that includes an unsupported
  register, and answers at most 32 registers per read.

## Connections

The single-phase ASP has three ways in, and HelioDash reads it through each
of them, all verified on an ASP48100S200-H:

| Port | Bus settings | Notes |
|---|---|---|
| RS485 | `rtu` on a USB adapter, or `rtu_over_tcp` / `modbus_tcp` through a gateway | 9600 8N1 |
| USB type B | `rtu`, port `/dev/ttyUSB0`, 9600 8N1 | a built-in USB-serial converter (QinHeng CH340, `1a86:7523`), which Linux's `ch341` driver serves; a USB A-B cable is all it needs |
| WiFi data logger | `solarman_v5`, see [Solarman WiFi data loggers](../../DEVICES.md#solarman-wifi-data-loggers) | about 75 ms a request |

All three answer with the same slave ID, 1 by default. RS485 and USB work
independently: one HelioDash read the inverter over USB while another read it
over RS485, with no timeouts on either. The WiFi data logger is not
independent of USB: polled at the same time, each gets broken answers and
answers to the other's requests. A logger that is only plugged in disturbs
USB too, less often, as it seems to poll the inverter on its own. To read
over USB, unplug the logger. On a Linux host, name the USB port by its stable
path, such as `/dev/serial/by-id/usb-1a86_USB_Serial-if00-port0`.

## Profile differences

| | `srne/asp` | `srne/asp_sh3` |
|---|---|---|
| AC points | phase C, see [Single-phase register map](#single-phase-register-map) | phases A, B and C, and their sums |
| `machine_state` list | single-phase 8-12 kW list | protocol list |
| Battery voltage settings | twelve, writable | boost, float and recharge, read-only |
| Versions, fault codes 3-4, kWh counters, more settings | read, see [Points of the single-phase profile](#points-of-the-single-phase-profile) | not yet read |
| Grid import energy | load plus battery charged from the grid, see [Grid import](#grid-import) | `0xF048` alone |
| Timed charging | writable; storm charge drives it | read-only; storm charge drives it |
| Timed discharging | writable | not yet read |
| Storm charge | yes, not yet tried on hardware; the grid check reads the single phase | yes, see [Storm charge](#storm-charge) |
| PV and maximum charge current limit | 200 A | 260 A |
| Utility charge current limit | 120 A | 120 A |
| Reads | may span up to 8 unused registers, see [Read planning](#read-planning) | touching registers only |

The ASP SH3 lacks the single-phase additions only because none has been
checked on three-phase hardware yet: one unsupported register in a read block
makes the whole read fail. See
[Still to check on a three-phase unit](#still-to-check-on-a-three-phase-unit).

## Single-phase ASF and ASP (`srne/asp`)

### Single-phase register map

The single-phase models report their one AC phase as phase C (L3) and leave
phases A and B at zero. The `srne/asp` profile therefore reads the AC points from
the phase C registers. The `single_phase` profile of srne-inverter-to-mqtt read
phase A and showed zero load on these models.

| Point | `srne/asp` (phase C) | `single_phase` of srne-inverter-to-mqtt (phase A) |
|---|---|---|
| `grid_voltage` | `0x022B` | `0x0213` |
| `grid_current` | `0x0239` | `0x0214` |
| `grid_power` | `0x023C` | `0x023A` |
| `inverter_voltage` | `0x022D` | `0x0216` |
| `load_current` | `0x0231` | `0x0219` |
| `load_power` | `0x0233` | `0x021B` |
| `load_apparent_power` | `0x0235` | `0x021C` |

Grid and inverter frequency (`0x0215`, `0x0218`) are shared by all phases.

`machine_state` (`0x0210`) uses the protocol's list for European-standard
single-phase 8-12 kW models: 0 Initialization, 1 Standby, 2 AC Power
Operation, 3 Inverter Operation.

The battery energy estimates are replaced by the inverter's own kWh
counters, `total_battery_charge_energy` and `total_battery_discharge_energy`.

### Grid import

The inverter counts the energy taken from the grid in two parts: the load
supplied from the grid (`0xF03D` today, `0xF048` in total) and the battery
charged from the grid (`0xF04C`, `0xF054`). Neither alone is the grid import;
on a unit that charges its battery from the grid, the first stays near zero.
The profile therefore computes `today_grid_import_energy` and
`total_grid_import_energy` as their sums and maps the grid import metrics to
them. The first part keeps its points, `today_energy_import` and
`total_energy_import`, named "Load Energy from Grid".

With the load-only counter, the energy losses and efficiency came out
meaningless: on the live units, -1133 kWh and 116 % for one and 1.9 % for the
other. A sum is reported only when both counters are known.

### PV inputs

Earlier releases read PV1 alone as `pv_voltage`, `pv_current` and
`pv_power`, so the power of a second string was missing from the unit, the
system view and the energy balance; Home Assistant removes the two retired
entities, and `pv_power` keeps its entity.

The inverter's own total, `pv_total_power` (`0x010A`, PvTotalPower), stays
a read-only point and is not used for `pv_power`: firmware 8.18 does not
fill it. On 2026-12-15 the main unit read 0 there while its two inputs
delivered 1897 W (1082 W and 815 W).

On the charger unit only PV2 is connected; its PV1 reads 0 V, and before
both inputs were read it reported no PV power at all.

### Points of the single-phase profile

The web panel shows every point under its section.

| Section | Points |
|---|---|
| Device | `software_version` (`0x0014`), `control_panel_version` (`0x0016`), `protocol_version` (`0x001C`), `rs485_address` (`0xE200`), `parallel_mode` (`0xE201`), `inverter_clock` (`0x020C`) |
| Battery | `battery_charge_current_grid` (`0x021E`), `battery_charge_current_pv` (`0x0224`) |
| Inverter | `fault_code_3`, `fault_code_4` (`0x0206`-`0x0207`), `dc_bus_voltage` (`0x0212`), `inverter_current` (`0x022F`) |
| Grid, Load | `grid_apparent_power` (`0x023F`), `load_ratio` (`0x0237`) |
| Battery Charging | `charge_overvoltage` (`0xE005`), `charge_limit_voltage` (`0xE006`), `equalizing_charge_voltage` (`0xE007`) |
| Battery Discharge | `battery_recovery_voltage` (`0xE00B`), `battery_undervoltage_alarm` (`0xE00C`), `over_discharge_voltage` (`0xE00D`), `discharge_limit_voltage` (`0xE00E`), `over_discharge_delay` (`0xE010`), `maximum_discharge_current` (`0xE021`) |
| Source Switching | `switch_to_utility_voltage` (`0xE01B`, menu [04], 40-52 V), `switch_to_inverter_voltage` (`0xE022`, menu [05], 48-60 V) |
| Output | `ac_input_range` (`0xE20B`), `output_voltage` (`0xE208`), `output_frequency` (`0xE209`) |
| Schedule | timed charge slots (`0xE026`-`0xE02C`) and timed discharge slots (`0xE02D`-`0xE033`), writable, see [Time-slot charging and discharging](#time-slot-charging-and-discharging) |
| Energy | battery energy in kWh (`0xF04C`-`0xF055`), `total_inverter_work_time` and `total_utility_work_time` (`0xF04A`-`0xF04B`) |

### Writable battery voltages

| Point | Register | Menu | Range |
|---|---|---|---|
| `boost_charge_voltage` | `0xE008` | [09] | 48-58.4 V |
| `float_charge_voltage` | `0xE009` | [11] | 48-58.4 V |
| `boost_return_voltage` | `0xE00A` | [37], recharge | 44-54 V |
| `charge_limit_voltage` | `0xE006` | none | 48-58.4 V |
| `equalizing_charge_voltage` | `0xE007` | [17] | 48-58 V |
| `boost_charging_time` | `0xE012` | [10] | 10-900 min, 5 min steps |
| `battery_recovery_voltage` | `0xE00B` | [35] | 44-54.4 V |
| `battery_undervoltage_alarm` | `0xE00C` | [14] | 40-52 V |
| `over_discharge_voltage` | `0xE00D` | [12], output off after the delay | 40-48 V |
| `discharge_limit_voltage` | `0xE00E` | [15], output off at once | 40-52 V |
| `over_discharge_delay` | `0xE010` | [13] | 5-50 s, 5 s steps |
| `switch_to_utility_voltage` | `0xE01B` | [04] | 40-52 V |
| `switch_to_inverter_voltage` | `0xE022` | [05] | 48-60 V |

The voltages take 0.4 V steps. A discharge write must keep the order
limit < over-discharge < under-voltage alarm < recovery; the manual allows
the limit voltage to be set only for the USER, L14-L16 and N13-N14 battery
types. The charge voltages let charging be tuned to the PV,
for example on a unit that charges only from the sun; the manual allows
boost to be set only for the USER, L14-L16 and N13-N14 battery types, and
float not after successful BMS communication. A write must keep the order
recharge < float <= boost < `charge_overvoltage`; the other voltages are
read from the inverter when the write is made. With the battery connected
by voltage only, the two switch voltages, not the SOC thresholds, switch
SBU and SOL mode between battery and utility; the one to utility must stay
below the one to inverter.

The charge termination current (`charge_termination_current`, `0xE01C`)
takes 2-10 A in 0.1 A steps; the inverter refuses less than 2 A.

A write to the boost voltage also changes the float and the equalizing
voltage: on a live ASP unit (2026-12-22) both followed it from 54.4 to 54.8 V
each time, and the equalizing voltage followed it back down. Writes to the
float, equalizing and charge limit voltages change nothing else. So set boost
first, then float. The web panel says so before the write, and HelioDash reads
both voltages again right after it. Not checked: whether boost also raises a
float set below it on purpose when boost is lowered.

The charge limit voltage has no menu item; protocol V2.07 lists `0xE006` as
read/write and calls it the over-charging protection voltage. HelioDash keeps
it, and the equalizing voltage, below `charge_overvoltage`. The manual allows
the equalizing voltage to be set only for the FLd, SLd and USER battery
types, yet a unit set to LFP x16 took it. The menu lets the boost charging
time start at 5 min, the protocol at 10. A live ASP unit took and read back
writes to all three on 2026-12-22.

The charge overvoltage protection (`0xE005`), the maximum discharge
current (`0xE021`, not in the ASP menu; read in 0.1 A, as the main unit's
1000 for the protocol's 0-200 A range shows), the output voltage and
frequency and the battery type stay read-only.

The AC input range (`ac_input_range`, `0xE20B`, menu [03]) is writable: APL
takes 90-280 V from the grid, UPS 170-280 V. The manual allows APL only in
the off-grid mode. The web panel asks for confirmation before the change. A
live ASP unit running from the battery took UPS and then APL again
(2026-12-22).

The maximum discharge current came in protocol V1.99 (April 2024); before,
`0xE021` was a reserved register. Of the two live units, both on firmware
8.18, the one made in autumn 2024 reads 100.0 A, the protocol default, and
the one made in 2023 reads 0. That 0 is most likely a register never filled
at the factory, not a limit that was set. Whether firmware 8.18 applies the
register, and whether it takes 0 as no limit or as 0 A, has not been
checked; the battery current (`0x0102`) of the 2023 unit while it carries
its load from the battery would tell. Until then the register stays
read-only, since writing 100 A to that unit could change how it runs.

Not read, because both live units report nothing useful: battery SOH and
capacity (`0x0104`-`0x0106`, 0 without a BMS link), the ambient temperature
(`0x0223`, a fixed 120.0 °C), the work days and today's work time (`0xF031`,
`0xF03E`-`0xF03F`, 0 while running).

### Time-slot charging and discharging

The slots and both enable flags are writable (menu items [40]-[53]):

| Points | Registers | Menu | Value |
|---|---|---|---|
| `timed_charge_slot_1_start` ... `timed_charge_slot_3_end` | `0xE026`-`0xE02B` | [40]-[45] | `HH:MM`, 00:00-23:59 |
| `timed_utility_charging` | `0xE02C` | [46] | Disabled / Enabled |
| `timed_discharge_slot_1_start` ... `timed_discharge_slot_3_end` | `0xE02D`-`0xE032` | [47]-[52] | `HH:MM`, 00:00-23:59 |
| `timed_discharging` | `0xE033` | [53] | Disabled / Enabled |

A slot is stored as hour × 256 + minute. The web panel shows a time field,
Home Assistant a text entity that takes `HH:MM`.

Enabling a function changes how the inverter runs, per the manual:

- Time-slot charging alone switches the output source mode to SBU; the
  utility charges the battery and carries the load only in the charging
  slots, or when the battery is under voltage.
- With time-slot discharging also enabled, the mode switches to UTI: the
  utility charges in the charging slots, and the battery carries the load in
  the discharging slots or when the utility fails (pure off-grid mode only).
- Time-slot discharging alone switches the mode to UTI and discharges the
  battery only in its slots or when the utility fails.

The slots follow the inverter clock (`inverter_clock`), so set it first. The
web panel asks for confirmation before enabling either function. HelioDash
does not check the slots against each other. The ASP SH3 firmware refuses to
enable timed charging while a slot is zero length (such as 00:00-00:00); the
single-phase ASP has not been tried, so if the write is refused, give each
unused slot a short window first.

Writes to the charging slots and `timed_utility_charging` are refused while a
storm charge session runs, since the session restores them when it ends.

### Read planning

The `srne/asp` profile lets one read span up to 8 unused registers, which cuts the
slow cycle from 40-odd reads to nine; every resulting read lies inside a
block both live units answered in full on 2026-12-14:

| Block | Next unsupported registers |
|---|---|
| `0x000B`-`0x001C` | |
| `0x0100`-`0x0111` | |
| `0x0204`-`0x023F` | `0x0240`-`0x0242` |
| `0xE000`-`0xE03B` | `0xE03E`-`0xE04D` |
| `0xE200`-`0xE21B` | |
| `0xF02C`-`0xF055` | `0xF056` and later |

A test keeps the ASP reads inside these blocks; the other SRNE profiles read
only touching registers.

### Validation

Checked on a live ASP unit over a Modbus TCP gateway, running on battery
without grid, by reading `0x0210`-`0x023F` one register at a time:

| Register | Value | Meaning |
|---|---|---|
| `0x0210` | 3 | Inverter Operation |
| `0x021B`, `0x0216` | 0 | phase A load power and inverter voltage |
| `0x022D` | 230.6 V | phase C inverter voltage |
| `0x0231` | 8.3 A | phase C load current |
| `0x0233` | 1804 W | phase C load power |
| `0x0235` | 1922 VA | phase C load apparent power |
| `0x0240`-`0x0242` | no answer | home load registers, not supported |

The grid registers read zero because the grid was absent; their phase C
mapping follows the owner's observation with grid present and still needs a
check with live grid values.

## Three-phase ASP SH3 (`srne/asp_sh3`)

The notes in this section were validated on an SPI-12K-H3P installation named
`srne-002` during the development of
[`srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt), the
project HelioDash grew out of:

- battery: 48 V with BMS communication;
- utility: three phases connected to AC IN;
- protected loads: connected only to AC OUT;
- external CT: none, and the packaged OEM system does not support one;
- Modbus transport: a Modbus TCP gateway.

This topology needs no external CT: the inverter only measures the power that
passes through its own AC IN and AC OUT terminals.

### No export

The ASP SH3 is an off-grid storage inverter. Its AC input is used for utility
bypass and battery charging. The manual describes an `AC output reverse`
protection that keeps the inverter output from backfeeding the bypass AC
input.

These values were read from `srne-002` on 2026-07-26:

| Register | Address | Raw value | Meaning |
| --- | ---: | ---: | --- |
| Grid operating mode | `0xE037` | `0` | Grid-connected operation disabled |
| Grid-connected active power | `0xE400` | `0` | No configured export |
| Today energy export | `0xF02C` | `0` | No recorded export |
| Total energy export | `0xF032` | `0` | No recorded export |

That check returned `0.0 V` on grid phases A, B and C and `0.00 Hz` for the
grid frequency because utility power was not reaching AC IN. After the
upstream connection was restored, the same registers reported about 233-235 V
per phase and 50 Hz. Grid-connected export mode was not required and must not
be enabled to work around a missing AC input.

HelioDash exposes the grid-connected controls only on the `srne/hesp_sh3` profile.
They are hidden on `srne/asp_sh3`, even though the shared firmware answers at the
same addresses, and Home Assistant removes them where older releases showed
them.

### Utility bypass and recovery charging

Utility bypass is separate from grid-connected export. The intended sequence:

1. PV powers AC OUT and charges the battery when energy is available.
2. The battery supplements PV while its SOC is above the utility-switch point.
3. At the configured low-SOC threshold, AC OUT switches to utility bypass.
4. Utility may charge the battery according to the selected charging mode.
5. The inverter returns to PV and battery output after reaching the
   configured restart SOC.

For this behavior, use:

- AC output source priority: `SBU` (PV, battery, then utility);
- switch to utility SOC: high enough to switch before the BMS low-capacity
  stop;
- switch to inverter SOC: above the utility-switch threshold, for hysteresis;
- grid charge current: a value both the inverter and the BMS support.

`PV Only` (`OSO`) prevents utility charging during normal operation. It does
not enable or disable utility bypass. SRNE firmware may override the normal
charging priority during BMS low-capacity recovery or lithium-battery
activation, using AC IN to reach the configured restart SOC. This was
observed on a single-phase SRNE inverter and still has to be confirmed on the
ASP SH3 with AC IN present.

Keep `PV Only` when grid charging is wanted only as a protective low-SOC
recovery. Use `Hybrid` only when the utility should also supplement weak PV
in normal operation.

### Storm charge

HelioDash offers a managed storm charge on `srne/asp` and `srne/asp_sh3`
(and on `srne/hesp_sh3`), to charge from the utility before an expected
outage. No SRNE model has such a function: it is an application workflow on
top of timed utility charging, not a single Modbus register. It was worked
out and run on an ASP SH3 (`srne-002`); on the single-phase ASP it uses the
same registers, which the protocol gives both, and has not been run yet. On
the single-phase ASP the grid check reads `grid_voltage`, its one phase.

On the single-phase ASP (`srne/asp`) storm charge no longer uses the time
slots. In this order it turns timed utility charging off, then timed
discharging, each with two seconds for the inverter to take the change,
then sets the output source priority to `Solar, Utility, Battery` and the
charger source priority from `PV Only` or `PV Priority` to `Hybrid`. With
the output on `Utility` alone the inverter did not charge from the grid
(about 1 A at a 80 A limit); with `Solar, Utility, Battery` and `Hybrid` it
charged at its 100 A limit, 6.1 kW from the grid (2026-12-20). Newer
firmware offers only `Hybrid` and `PV Only` for the charger. It restores them in
reverse, so the time slots come back last and unchanged. This follows the
experience of SRNE owners that the slots must be off before the modes
change. The ASP SH3 and HESP profiles still use the timed charge window
described below, which was verified on the ASP SH3; there `Hybrid` without
it only supplemented the output.

On the ASP SH3 and HESP, on start, the service saves and then temporarily
changes:

1. the battery charge cut-off SOC, to the selected target, only with BMS
   communication (see "SOC settings need BMS communication");
2. the mains charge current limit, to the selected maximum;
3. the charger source priority, from `PV Only` or `PV Priority` to
   `Hybrid`: `PV Only` keeps the utility from charging, and with
   `PV Priority` the utility charges only when PV falls short, so on a sunny
   day it would only carry the load. `Utility Priority` is left alone; the
   ASP SH3 firmware refused writes of it;
4. on the single-phase ASP, timed discharging, to disabled when enabled, so
   that its windows do not work against the charge (the ASP SH3 and HESP
   profiles do not describe timed discharging);
5. all three timed utility charge slots, to `00:01-23:59`;
6. timed utility charging, to enabled.

Without BMS communication the inverter derives the SOC from the battery
voltage, and it jumps with the charge: on 2026-12-20 a session on the
single-phase ASP went from 70 to 74 % in 33 s at 78 A, and the SOC fell
from 86 to 69 % at rest within minutes. A session then stops at a voltage
instead: once the battery has held the boost charge voltage, less 0.2 V,
for five minutes. The selected target SOC is not used.

Verified on 2026-12-20 on a single-phase ASP48100S200-H with one LFP
battery: with CAN BMS, sessions at 10, 80 and 100 A reached their target
SOC (92 and 93 %) and restored every setting; a session survived a restart
of HelioDash, which applied its settings again. At 100 A the battery took
about 101 A (5.4 kW) while the grid supplied 6.0 kW, about 87 %
efficiency, and the grid voltage sagged from 206 to 184 V. Without BMS
communication the SOC settings were refused at once and a session left the
target SOC alone.

While timed utility charging runs, the inverter switches its output source
to the utility by itself (seen on the single-phase ASP, 2026-12-20), so
storm charge does not change the output source priority.

The whole seven-word timed charge schedule is captured before the first
change. If any write is rejected, the start fails and every captured setting
is restored.

The manual states that enabling timed utility charging changes the power
supply mode during the configured period. This is the documented way to move
AC OUT to utility bypass and let the utility charge the battery at the same
time.

The previous values are restored when the target SOC is reached, on manual
cancellation, after the configured timeout, after grid loss, or when a fault
is reported. An active session survives process restarts through the
`<config>.storm-charge-state.yaml` recovery file. Manual writes to the target
SOC and mains current registers, and service configuration changes, are
refused while a session runs.

The selected current is a battery-side limit. The web panel estimates power
as that current times the live battery voltage; the actual power still
depends on PV and load, inverter derating and the BMS charge current limit.
Utility charging is capped at 120 A.

Live validation on `srne-002` on 2026-07-31 found two firmware limits:

- `Utility Priority` (`CUb`, raw value 1) was rejected with Modbus exception
  3, even after utility bypass had been stable for 25 seconds.
- `Hybrid` (`SNU`, raw value 2) was accepted but only supplemented AC OUT.
  With 463 W PV, 477 W grid input and 999 W load, the battery kept
  discharging instead of charging toward the target.

Modbus protocol V1.96 gives the alternative, parameters 40-46:

| Register | Name | Encoding |
| --- | --- | --- |
| `0xE026` / `0xE027` | Utility charge slot 1 start / end | hour in high byte, minute in low byte |
| `0xE028` / `0xE029` | Utility charge slot 2 start / end | hour in high byte, minute in low byte |
| `0xE02A` / `0xE02B` | Utility charge slot 3 start / end | hour in high byte, minute in low byte |
| `0xE02C` | Timed utility charging | `0` disabled, `1` enabled |

Live reads on `srne-002` confirmed that this seven-register block is present;
all values were zero at first. A live write showed that the firmware turns a
`00:00` start into `00:01` and checks all three slot pairs when the function is
enabled. Storm charge uses this function instead of changing the output or
charger source priority.

The completed live test on 2026-07-31 used an 80 % target, a 10 A utility
limit and a five-minute timeout. Before activation, the battery current was
`+14.4 A` (discharging). Once the timed function was enabled, it went to
`-16.4 A` (charging), with about 1.49 kW from the utility, 227 W from PV and
984 W to the load. Manual cancellation restored the original seven zero words;
a direct read afterwards confirmed `0xE026-0xE02C = [0, 0, 0, 0, 0, 0, 0]`.

### Low SOC incident

When the inverter failed to recover from a low battery, the values were:

| Setting or state | Value |
| --- | ---: |
| Battery SOC | 11% |
| Switch to utility SOC | 11% |
| Switch to inverter SOC | 25% |
| Battery discharge cut-off SOC | 10% |
| Battery low SOC alarm | 18% |
| Charger source priority | PV Only |
| Machine state | Standby |
| Fault code 1 | 30 (`BatCapacityLow1`) |
| Fault code 2 | 32 (`BatCapacityLowStop`) |

The utility-switch threshold was too close to the low-capacity shutdown
point: the BMS and inverter could reach `BatCapacityLowStop` before the bypass
transition finished. A safer starting point:

| Setting | Suggested starting value |
| --- | ---: |
| Switch to utility SOC | 20% |
| Switch to inverter SOC | 30% |
| Battery low SOC alarm | 15-18% |
| Battery discharge cut-off SOC | 10% |
| Charger source priority | PV Only; Hybrid only for normal grid-assisted charging |

These are operational starting points, not battery limits. The BMS charge and
discharge limits remain authoritative.

### SOC settings need BMS communication

On 2026-12-20 two single-phase ASP48100S200-H with LFP x16 batteries and no
BMS communication dropped every write to the SOC settings (`0xE00F`,
`0xE01D`-`0xE020`) without an answer, with function 06 and with
function 16, while voltage settings took writes at once. With one battery
connected over CAN (`bms_communication_enable` = CAN BMS, protocol 17) the
same write to the low SOC alarm was answered and read back at once. Without
BMS communication the inverter works from the battery voltage thresholds.

All SRNE profiles therefore refuse SOC settings while
`bms_communication_enable` is `Disabled`, with "SOC settings work only with
BMS communication", instead of a timeout. With BMS communication on, the
inverter also took its maximum charge current from the BMS: it read 80 A
instead of the 150 A set.

### SOC threshold constraints

The SRNE Modbus V1.92 register table gives these ranges:

| Register | Setting | Documented range |
| --- | --- | ---: |
| `0xE00F` | Battery discharge cut-off SOC | 0-100% |
| `0xE01E` | Battery low SOC alarm | 0-100% |
| `0xE01F` | Switch to utility SOC | 0-100% |
| `0xE020` | Switch to inverter SOC | 1-100% |

The table gives no constraints between registers. Live tests on the ASP SH3
showed that its firmware also requires a five-percentage-point gap in this
sequence, which HelioDash checks before writing:

```text
Battery discharge cut-off SOC
    + 5 percentage points <= Battery low SOC alarm
    + 5 percentage points <= Switch to inverter SOC
```

With the cut-off SOC at 10 %, lowering the alarm from 15 % to 14 % returned
Modbus exception 3 (`illegal data value`). With the alarm at 16 %, an
inverter-switch threshold of 21 % was accepted and 20 % was rejected. The
settings were restored to 10 % cut-off, 15 % alarm and 20 % inverter-switch
SOC after the test.

### Model identification

The SRNE protocol defines the model text at `0x000C`-`0x0013`, the software
and hardware versions at `0x0014`-`0x0017` and the serial number at
`0x0018`-`0x0019`. On the `srne-002` firmware, the model and serial number
read zeros, and the version registers return data in an encoding that does
not match the older protocol examples. Select `srne/asp_sh3` explicitly in the
configuration; HelioDash does not detect the model.

### Still to check on a three-phase unit

The single-phase profile reads these points; on a three-phase unit each needs
a read that the firmware answers before `srne/asp_sh3` can read it too:

- versions and settings: `0x0014`-`0x001C`, `0xE200`-`0xE21B`;
- fault codes 3-4 and the DC bus voltage: `0x0206`-`0x0212`;
- the battery voltage settings beyond boost, float and recharge:
  `0xE005`-`0xE022`, and whether they can be written;
- timed discharging: `0xE02D`-`0xE033`;
- the kWh counters and work times: `0xF04A`-`0xF055`;
- the `machine_state` list: whether the three-phase firmware uses the
  single-phase 8-12 kW list;
- whether the inverter's own `pv_total_power` (`0x010A`) is filled.

## Inverter clock

The inverter RTC is three contiguous read/write registers:

| Register | High byte | Low byte |
| --- | --- | --- |
| `0x020C` | year since 2000 | month |
| `0x020D` | day | hour |
| `0x020E` | minute | second |

The Controls view reads them on demand and can write the browser's local wall
clock. Home Assistant gets a button that sets them to HelioDash's local time
and a sensor of the clock's drift, see
[Storm charge and the clock](../../DEVICES.md#storm-charge-and-the-clock).
HelioDash does not synchronize the clock on its own, because its time zone may
differ from the inverter's. On `srne-002` the original value was
invalid (`2022-13-14 22:25:52`): the factory RTC had never been set.

## References

- ASP V1.6, single-phase 8-10 kW
- [ASP V1.9, single-phase 8-12 kW](https://www.srnesolar.com/userfiles/files/2026/09/21/SRNE_ASP%20series_ASP48100S200-H(8-12kW)_EU_Solar%20storage%20inverter_User%20Manual_EN_V1.9[20260821].pdf) (SRNE download)
- ASF V1.8, single-phase 8-10 kW
- [ASP SH3 V1.4, three-phase 8-12 kW](https://www.srnesolar.com/userfiles/files/2026/01/05/SRNE_ASP%20series_EU_Three-phase_8-12kW_All-in-one%20solar%20charge%20Inverter_Usermanual_V1(1).pdf) (SRNE download)
- SPI H3P V1.0, three-phase 8-12 kW
- SRNE Modbus protocol V2.07, V1.96, V1.92
- [Reference index](../../reference/README.md): every document, its official source where there is one, and its SHA-256; the files are in the private `solargo-reference` repository
