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
[SRNE Modbus protocol](reference/srne-modbus-V2.07.pdf), but report their one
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

Two more differences from the original profile:

- `machine_state` (`0x0210`) uses the protocol's list for European-standard
  single-phase 8-12 kW models: 0 Initialization, 1 Standby, 2 AC Power
  Operation, 3 Inverter Operation;
- the battery voltage settings (`0xE008`-`0xE00A`) are expressed in the
  protocol for a 12 V battery; the profile scales them for 48 V, so a raw
  value of 138 reads 55.2 V.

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
