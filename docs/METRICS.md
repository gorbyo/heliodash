# Canonical metrics

Every driver names its points in its own way. HelioDash's core, the web panel
and automations read telemetry through canonical metrics instead: fixed,
vendor-neutral IDs with a fixed unit and sign. The definitions live in
[`internal/metrics`](../internal/metrics/metrics.go).

A driver maps a point to a metric with `registers.Register.Canonical`. The
point keeps its own ID, so MQTT topics and Home Assistant entities do not
change. `/api/v1/status` reports the metric of each value in its `canonical`
field.

## Impossible values

A device now and then gives a value that cannot be, such as a state of charge
of 248% or 1200 A from a PV string. HelioDash drops a value outside the wide
limits of its metric, set in
[`internal/metrics/possible.go`](../internal/metrics/possible.go), as it reads
it: the last good one stays for up to 2 minutes, then the point has no value.
The log names the point, once an hour at most. A point without a metric, and
an energy, is not checked.

## Sign convention

A positive value means energy flows from the source into the home system,
the same convention as Home Assistant:

| Metric | Positive | Negative |
|---|---|---|
| `grid_power`, `grid_power_lN` | importing from the grid | exporting to the grid |
| `battery_power`, `battery_current` | discharging | charging |
| `pv_power`, `pvN_power`, `load_power` | always ≥ 0 | — |

AC and PV currents are RMS magnitudes; only the battery current is signed.
A point may carry a canonical mapping only if its decoded value already uses
the metric's unit and sign. Otherwise the driver must convert it first, for
example with a negative `Scale`.

## Metrics

| Group | IDs | Unit |
|---|---|---|
| Battery | `battery_soc` | % |
| | `battery_voltage` | V |
| | `battery_current` | A |
| | `battery_power` | W |
| | `battery_temperature` | °C |
| | `battery_soh` | % |
| | `battery_remaining_capacity`, `battery_full_capacity` | Ah |
| | `battery_cycles` | |
| | `battery_cell_voltage_max`, `battery_cell_voltage_min` | V |
| | `battery_charge_current_limit`, `battery_discharge_current_limit` | A |
| PV | `pv_power` (total) | W |
| | `pvN_voltage`, `pvN_current`, `pvN_power` for strings 1–4 | V, A, W |
| Grid | `grid_power` (total) | W |
| | `grid_voltage`, `grid_current` (single-phase) | V, A |
| | `grid_voltage_lN`, `grid_current_lN`, `grid_power_lN` for phases 1–3 | V, A, W |
| | `grid_frequency` | Hz |
| Load | `load_power` (total) | W |
| | `load_current`, `load_apparent_power` (single-phase) | A, VA |
| | `load_current_lN`, `load_power_lN`, `load_apparent_power_lN` | A, W, VA |
| Inverter | `inverter_voltage`, `inverter_frequency` | V, Hz |
| Energy | `pv_energy_today`, `pv_energy_total` | kWh |
| | `grid_import_energy_today`, `grid_import_energy_total` | kWh |
| | `grid_export_energy_today`, `grid_export_energy_total` | kWh |
| | `load_energy_today`, `load_energy_total` | kWh |
| | `battery_charge_energy_total`, `battery_discharge_energy_total` | kWh |
| | `pv_energy_month`, `load_energy_month`, `grid_import_energy_month`, `grid_export_energy_month` | kWh |
| | `system_energy_losses_total` | kWh |
| | `system_efficiency_total` | % |
| Estimates | `battery_usable_energy` | kWh |
| | `battery_runtime`, `battery_time_to_full` | min |
| Grid state | `grid_available` (on or off), `grid_changed` (time) | |
| Outages | `outage_scheduled` (on or off), `outage_start`, `outage_end` (times), `weather_warning` | |
| Tariff | `tariff_zone` (day or night) | |
| | `grid_cost_today`, `grid_cost_month` | the tariff's currency |

The last three groups, the energies of the month and the estimates belong to
the [system view](DEVICES.md#the-system-view); HelioDash works them out itself.

## Derived metrics

Some metrics can be computed from others. A driver asks for one by adding a
synthetic point (`Synthetic: true`) mapped to the metric; HelioDash then
computes it from the canonical inputs and renders it with that point's
metadata:

| Metric | Computed as |
|---|---|
| `pv_power` | sum of `pvN_power` |
| `grid_power` | sum of `grid_power_lN` |
| `load_power` | sum of `load_power_lN` |
| `battery_power` | `battery_voltage` × `battery_current` |
| `system_energy_losses_total` | (`pv_energy_total` + `grid_import_energy_total`) − (`load_energy_total` + `grid_export_energy_total`) |
| `system_efficiency_total` | (`load_energy_total` + `grid_export_energy_total`) ÷ (`pv_energy_total` + `grid_import_energy_total`) × 100 |

Values that need vendor knowledge, such as the SRNE battery energy estimate
from amp-hour counters and the battery type, come from the driver's
`TelemetryDeriver`. A canonical value a driver computes this way also feeds
the computations above when no measured point maps that metric: the SRNE ASP
grid import, the sum of two inverter counters, enters the energy losses and
efficiency.
