# SRNE ASF and ASP single-phase inverters

Profile `asp` covers the SRNE ASF and ASP single-phase off-grid inverters
with a 48 V battery. It is the default SRNE profile, and `asf`, `asf_asp` and
the names of the former `single_phase` profile select it:

- ASF4880S180-H and ASF48100S200-H, solar charger inverters;
- ASP4880S180-H and ASP48100S200-H, solar storage inverters.

```yaml
devices:
  - id: inverter
    bus: main
    slave_id: 1
    driver: srne
    profile: asp
```

## Register map

These models speak the three-phase register map of the
[SRNE Modbus protocol](../../reference/inverters/srne-modbus-V2.07.pdf), but report their one
AC phase as phase C (L3) and leave phases A and B at zero. The `asp` profile
therefore reads the AC points from the phase C registers. The former
`single_phase` profile read phase A and showed zero load on these models; it
was removed.

| Point | `asp` (phase C) | former `single_phase` (phase A) |
|---|---|---|
| `grid_voltage` | `0x022B` | `0x0213` |
| `grid_current` | `0x0239` | `0x0214` |
| `grid_power` | `0x023C` | `0x023A` |
| `inverter_voltage` | `0x022D` | `0x0216` |
| `load_current` | `0x0231` | `0x0219` |
| `load_power` | `0x0233` | `0x021B` |
| `load_apparent_power` | `0x0235` | `0x021C` |

Grid and inverter frequency (`0x0215`, `0x0218`) are shared by all phases.

Other differences from the original profile:

- `machine_state` (`0x0210`) uses the protocol's list for European-standard
  single-phase 8-12 kW models: 0 Initialization, 1 Standby, 2 AC Power
  Operation, 3 Inverter Operation;
- `grid_power` (`0x023C`) is positive while importing, unlike the protocol
  table, so the profile does not invert it: a unit charging its battery from
  the grid read +4849 W;
- the battery voltage settings are expressed in the protocol for a 12 V
  battery; the profile scales them for 48 V (×0.4), so a raw value of 138
  reads 55.2 V;
- `output_source_priority` (`0xE204`) also offers 3, SUB (Solar, Utility,
  Battery), which the ASP manual lists although the protocol table does not;
- the charge current limits follow the 10 kW models: 200 A for
  `pv_charge_current_setup` and `maximum_charge_current`, 120 A for
  `mains_charge_current_limit`;
- the battery energy estimates are replaced by the inverter's own kWh
  counters, `total_battery_charge_energy` and
  `total_battery_discharge_energy`;
- the grid import adds the battery charged from the grid, see below.

## Grid import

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

## PV inputs

The ASP has two MPPT inputs (PV1 and PV2 in the manual). The profile reads
both, `pv1_voltage`, `pv1_current`, `pv1_power` (`0x0107`-`0x0109`) and
`pv2_voltage`, `pv2_current`, `pv2_power` (`0x010F`-`0x0111`), and computes
`pv_power` as their sum, as the three-phase profiles do. Earlier releases
read PV1 alone as `pv_voltage`, `pv_current` and `pv_power`, so the power of
a second string was missing from the unit, the system view and the energy
balance; Home Assistant removes the two retired entities, and `pv_power`
keeps its entity.

The inverter's own total, `pv_total_power` (`0x010A`, PvTotalPower), stays
a read-only point and is not used for `pv_power`: firmware 8.18 does not
fill it. On 2026-12-15 the main unit read 0 there while its two inputs
delivered 1897 W (1082 W and 815 W).

On the charger unit only PV2 is connected; its PV1 reads 0 V, and before
both inputs were read it reported no PV power at all.

## Points added by the profile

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

## Writable battery voltages

| Point | Register | Menu | Range |
|---|---|---|---|
| `boost_charge_voltage` | `0xE008` | [09] | 48-58.4 V |
| `float_charge_voltage` | `0xE009` | [11] | 48-58.4 V |
| `boost_return_voltage` | `0xE00A` | [37], recharge | 44-54 V |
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
SBU and SOL mode between battery and utility.

The charge protection voltages (`0xE005`-`0xE007`), the maximum discharge
current (`0xE021`, not in the ASP menu; read in 0.1 A, as the main unit's
1000 for the protocol's 0-200 A range shows), the output settings and the
battery type stay read-only.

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

## Time-slot charging and discharging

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
web panel asks for confirmation before enabling either function. SolarGo
does not check the slots against each other. The SPI H3P firmware refuses to
enable timed charging while a slot is zero length (such as 00:00-00:00); the
ASP has not been tried, so if the write is refused, give each unused slot a
short window first.

Storm charge overwrites the charging slots and `timed_utility_charging`,
and restores them when the session ends, so writes to them are refused
while a session runs. The discharging slots are not touched.

## Read planning

The firmware does not answer a read that includes an unsupported register,
and it answers at most 32 registers per read. The ASP profile lets one read
span up to 8 unused registers, which cuts the slow cycle from 40-odd reads to
nine; every resulting read lies inside a block both live units answered in
full on 2026-12-14:

| Block | Next unsupported registers |
|---|---|
| `0x000B`-`0x001C` | |
| `0x0100`-`0x0111` | |
| `0x0204`-`0x023F` | `0x0240`-`0x0242` |
| `0xE000`-`0xE03B` | `0xE03E`-`0xE04D` |
| `0xE200`-`0xE21B` | |
| `0xF02C`-`0xF055` | `0xF056` and later |

A test keeps the ASP reads inside these blocks; the other SRNE profiles read
only touching registers, as before.

## Validation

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

The inverter does not answer a read that includes an unsupported register,
such as `0x0240`-`0x0242`, so the profile never reads them. The grid
registers read zero because the grid was absent; their phase C mapping
follows the owner's observation with grid present and still needs a check
with live grid values.
