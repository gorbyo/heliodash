# Design: profile schema 2, every device in YAML

Status: done (steps 1 to 6). Target: v0.7.0.

## Goal

Describe every device, SRNE inverters included, by a YAML profile read by one
engine, and remove the Go driver `internal/drivers/srne` and the notion of a
driver altogether.
A new inverter family should need a profile, not code.

What stays in Go is vendor-neutral behaviour that a profile switches on and
parameterises: write preparation, cross-point write rules, clock control,
computed points and managed grid charging. There is no expression or script
language in profiles: these points write to inverters, and a closed set of
checked building blocks is easier to verify than free-form logic.

## What the SRNE driver does today

| Behaviour | Code | Schema 2 |
|---|---|---|
| Point catalog of three models, built by composition | `catalog.go`, `asp.go`, `profiles.go` | `points`, `extends`, `remove` |
| Canonical metrics, sections | `canonical.go`, `sections.go` | `canonical`, `section` per point (already in schema 1) |
| At most 32 registers per read | `MaxReadWords` | `max_read_words` |
| Unlock write to 0xE203 before every write, 100 ms pause | `PrepareWrite` | `write_prepare` |
| Order of battery voltage and SOC thresholds | `ValidateWrite` | `write_rules` |
| Read and set the clock, clock drift | `ReadClock`, `SetClock`, `clockDrift` | `clock` |
| Grid import as a sum of counters | `gridImport` | `compute: sum` |
| Battery energy from Ah counters and the nominal voltage of the battery type | `batteryEnergy` | `compute: product` with `lookup` |
| Time and SOC of the last switch between grid and battery | `switchValues` | `compute: on_change` |
| Storm charge on ASP SH3 | `gridcharge.go` | `grid_charge` |
| Features `clock`, `storm_charge` | `Features` | implied by `clock` and `grid_charge` |

Every field of `registers.Register` is already a field of a schema 1 point, so
`heliodash profile export` writes the SRNE catalogs without loss. Only the
behaviour in the table needs new schema.

## Schema 2

`schema: 2` is a superset of schema 1: every schema 1 file is a valid schema 2
file once its `schema` line is changed, and the parser reads both. New
top-level keys:

```yaml
schema: 2
manufacturer: SRNE
model: ASP SH3
kind: inverter
extends: base               # profile whose points and settings this one starts from
abstract: false             # true: only for extends, not offered for devices
remove: [pv2_voltage]       # point IDs of the base not present on this model
max_read_words: 32
max_read_gap: 8
critical_fast: [...]
write_prepare: {...}
write_rules: [...]
clock: {...}
grid_charge: {...}
points: [...]
```

### extends, abstract, remove

- `extends` names one profile, built-in or user, resolved by the same rules as
  `profile` in the configuration; a user profile may extend a built-in one. A name without a vendor, such as `base`, is
  looked up in the same vendor folder. Chains are allowed; a cycle is an
  error.
- The base's points come first, in order. A point of the child with the ID of a
  base point replaces it whole, in place. Other child points are appended.
- `remove` drops base points by ID; an unknown ID is an error, so that a typo
  is not silent.
- Top-level settings (`max_read_words`, `write_prepare`, `clock`, ...) are
  inherited and replaced whole by the child; `write_rules` and `critical_fast`
  are inherited unless the child sets them.
- `abstract: true` profiles are not listed in the panel and cannot be selected
  for a device.

SRNE becomes `srne/base` (abstract, the shared catalog), `srne/asp`,
`srne/asp_sh3` and `srne/hesp_sh3`.

### Names: vendor/model

Without drivers the vendor is no longer in the configuration, so it goes into
the profile name: `vendor/model`, one folder per vendor, both for built-in
profiles and in the user's `profiles/` folder.

The folder is the vendor that defines the register map, not the brand on the
case: `rfn/bms` for the RFN BMS in GSL Energy packs, whoever else builds it in,
`seplos/bms_v3` for the Seplos BMS in many brands of packs, `srne/asp_sh3` for
the inverter also sold as SPI H3P. One register map has one profile, so a fix
reaches every device that uses it. PROFILES.md lists which products use which
profile.

A brand that wants its own name in Home Assistant gets a thin profile that
extends the protocol's profile and changes only the names:

```yaml
# gsl/gsl051100a.yaml
schema: 2
extends: rfn/bms
manufacturer: GSL Energy
model: GSL051100A
```

Such profiles are optional; the protocol's profile is enough to read the
device.

- A name is exactly two parts joined by one `/`, each of `a-z`, `0-9`, `_` and
  `-`. Anything else, such as `..`, a leading `/` or a deeper path, is refused,
  so a configuration still cannot read files outside the profile folder.
- `profiles/srne/asp.yaml` next to the configuration replaces the built-in
  `srne/asp`, as a user profile replaces a built-in one today.
- The panel chooses a device's profile in two steps, vendor then model, as it
  chooses driver then profile today.
- The profile name is used in the configuration, the API and the key that
  tells the MQTT service that devices changed; it is not part of MQTT topics
  or Home Assistant entity IDs, so the `/` does not reach Home Assistant.
- The built-in profiles are renamed in the same release, since v0.7.0 changes
  the configuration anyway:

| Before | v0.7.0 |
|---|---|
| `driver: srne`, `profile: asp` | `srne/asp` |
| `driver: srne`, `profile: asp_sh3` | `srne/asp_sh3` |
| `driver: srne`, `profile: hesp_sh3` | `srne/hesp_sh3` |
| `eastron_sdm120` | `eastron/sdm120` |
| `rfn_bms` | `rfn/bms` |
| `seplos_bms_v3` | `seplos/bms_v3` |
| `seplos_bms_v3_system` | `seplos/bms_v3_system` |

### write_prepare

Writes sent before every write to the device, in order.

```yaml
write_prepare:
  - address: 0xE203
    value: 0
    timeout_ms: 500      # default: the bus timeout
    delay_ms: 100        # pause after the write
    accept: [exception_5, timeout]   # failures that are not logged as failures
```

A failure is logged and the real write goes on, as today. `timeout_ms` is the
v0.5.0 fix for gateways that do not answer the unlock: a short timeout instead
of the full 3 s. Each step runs with its own timeout, so the driver interface
`WritePreparer` takes a function that runs a step with a shorter bus timeout,
and `WritePrepareTimeout` is gone. A normal answer is never a failure, so
`accept` lists only `exception_<code>` and `timeout`.

### write_rules

Rules between writable points, checked before a write with the current raw
values of the other points.

```yaml
write_rules:
  # discharge: limit < over-discharge < under-voltage alarm < recovery
  - [discharge_limit_voltage, "<", over_discharge_voltage]
  - [over_discharge_voltage, "<", battery_undervoltage_alarm]
  - [battery_undervoltage_alarm, "<", battery_recovery_voltage]
  # charge: boost return < float <= boost < overvoltage protection
  - [boost_return_voltage, "<", float_charge_voltage]
  - [float_charge_voltage, "<=", boost_charge_voltage]
  - [boost_charge_voltage, "<", charge_overvoltage]
  # SOC thresholds, at least 5 points apart
  - [battery_discharge_cutoff_soc, "<", battery_low_soc_alarm, {gap: 5}]
  - [battery_low_soc_alarm, "<", battery_discharge_start, {gap: 5}]
  - [battery_discharge_stop, "<=", battery_discharge_start]
```

- Operators: `<` and `<=`; write the pair in ascending order. `gap` is in the
  points' units: with a gap, `<` means `a + gap <= b`.
- A rule applies when either point is written, so each pair is written once
  instead of twice as in Go. One change in behaviour: today a write of
  `charge_overvoltage` itself is not checked; with the rule it is.
- Both points must share scale and offset; the parser checks it. Errors show
  values in units, as today ("must be at least 5 percentage points below ...").

The exact pairs are copied from `ValidateWrite` and checked by its tests. The
discharge voltages and the overvoltage protection exist on the ASP only, so
`srne/base` holds the charge voltage and SOC rules and `srne/asp` sets the
whole list with the ASP's four extra rules. A test writes every value from 0
to 300 to every writable point of each model and checks that the profile
refuses exactly what the driver refuses.

### clock

```yaml
clock:
  point: inverter_clock          # a datetime point; read and written through it
  drift_point: inverter_clock_drift
  max_sync_offset: 15m           # optional, default 15m (today a constant in app.go): beyond it, a time zone mismatch, not drift
```

The point's type (`datetime`, 3 words) already decodes and encodes the SRNE
format, so the clock is read and set at the point's address with it. The
clock and drift points are the same on every SRNE model, so they and the
`clock` block live in `srne/base`. `max_sync_offset` reaches the app through
the new driver interface `ClockSyncLimiter`; without it the limit stays 15
minutes. The
panel and the Home Assistant button use the clock feature as today. Other clock layouts are
new types in `registers`, not new schema.

### compute

Synthetic points get a `compute` block. Only these forms exist:

```yaml
  - id: today_energy_import
    synthetic: true
    compute:
      sum: [today_load_from_grid, today_battery_charge_from_grid]

  - id: battery_charge_energy_total_estimate
    synthetic: true
    compute:
      product:
        - total_battery_charge_ah
        - lookup:
            point: battery_type          # by raw enum value
            values: {4: 44.8, 5: 48.0, 6: 51.2, 7: 22.4, 8: 25.6, 9: 28.8,
                     10: 25.9, 11: 29.6, 12: 48.1, 13: 51.8}
      scale: 0.001                       # Ah x V = Wh -> kWh

  - id: last_switch_to_grid_at
    synthetic: true
    type: string
    compute:
      on_change: {point: machine_state, to: "Grid", record: time}

  - id: last_switch_to_grid_soc
    synthetic: true
    compute:
      on_change: {point: machine_state, to: "Grid", record: battery_soc}
```

- `sum` and `product` report a value only when every input is known, with the
  newest input's time, as the Go code does.
- `lookup` maps a raw value to a number; an unknown value gives no result. It
  replaces parsing the battery type label in Go.
- `on_change` records the time, or another point's value, when `point` changes
  to the rendered value `to`.
- Synthetic points mapped to a canonical metric with a generic rule (`pv_power`,
  `battery_power`, ...) keep working without `compute`, as today.
- Clock drift is computed by the `clock` block, not by `compute`.
- Inputs are polled points only: derivers see the values read from the
  device, not other synthetic points.
- Two small differences from the Go code, both in rare cases: an `on_change`
  time takes the trigger's time, where Go took the newer of the trigger and
  the SOC; and a switch while the SOC is unknown records no SOC, where Go
  recorded 0.
- A test feeds the same polls to the driver's deriver and the profile's and
  compares every value, and checks that every computed point got one.

### grid_charge

Managed grid charging (storm charge) stays a Go procedure: capture the
settings, write the charge settings and schedule, watch, restore. The profile
names the points and values it uses.

```yaml
grid_charge:
  target_soc: battery_charge_cutoff_soc
  current: mains_charge_current_limit
  current_limit: maximum_charge_current       # optional upper bound for the requested current
  schedule:
    address: 0xE026
    words: 7
    values: [0x0001, 0x173B, 0x0001, 0x173B, 0x0001, 0x173B, 1]
    points: [timed_charge_slot_1_start, timed_charge_slot_1_end, timed_charge_slot_2_start,
             timed_charge_slot_2_end, timed_charge_slot_3_start, timed_charge_slot_3_end,
             timed_utility_charging]
  grid_check:
    voltage: {points: [grid_voltage_phase_a, grid_voltage_phase_b, grid_voltage_phase_c], min: 170, max: 280}
    frequency: {point: grid_frequency, min: 45, max: 65}
  faults: [fault_code_1, fault_code_2]
```

- Restore order stays as today: schedule, current, target SOC.
- The keys of the saved state stay `battery_charge_cutoff_soc`,
  `mains_charge_current_a` and `timed_charge_schedule`, so a storm charge
  interrupted by the upgrade still restores.
- The schedule values and their reasons (the firmware rejects zero-length
  slots and turns 00:00 into 00:01) go into comments in the profile.
- The last word of the schedule is its enable flag, as on the SRNE: written
  first when it turns the schedule off, last when it turns it on.
- The core takes the presence of `GridChargeController` to mean that a
  device can charge from the grid. So only a profile with `grid_charge`
  gets it: `Driver.Device()` wraps the profile driver in a type that adds
  the controller.
- Only `srne/asp_sh3` has `grid_charge`, as only its driver profile had the
  `storm_charge` feature. The Go driver implemented the controller for every
  SRNE model, so a configuration could name an ASP as `storm_charge.device`;
  the panel's own configuration here does. Such a configuration is no longer
  refused: a named device that cannot charge from the grid offers no storm
  charge.
- A test runs every controller method of `srne/asp_sh3` and of the driver on
  the same telemetry, including the grid limits' edges, and compares
  results, errors and the writes, also for a recovery state after its YAML
  round trip.

## Configuration

A device selects a profile only:

```yaml
devices:
  - id: srne_main
    bus: main
    slave_id: 1
    profile: srne/asp
```

There are no drivers any more. Every device speaks Modbus; what differs is
the transport, which belongs to the bus (RTU, RTU over TCP, Modbus TCP,
Solarman V5, BLE through ESPHome), and the vendor's conventions on top of
Modbus, which the profile describes. The `driver` key is removed from the
configuration, the panel and the API.

Per the project's rule of no migration code, a configuration that still has
`driver` is refused with a message that names the replacement: `driver: srne`
with `profile: asp` becomes `profile: srne/asp`, `driver: modbus` is dropped,
and a schema 1 profile name gets its vendor folder (table above). A profile
name without a vendor is refused with the new name in the message. The CHANGELOG says the same.

As built in step 5:

- `config.DeviceConfig` keeps the old key only as `LegacyDriver`, read and
  never written, so that the refusal can name the replacement;
  `modbusprofile.LegacyName` builds it.
- The panel picks a manufacturer, the vendor folder labelled with the
  profiles' `manufacturer`, and then a model. `GET /api/v1/profiles`
  replaces `GET /api/v1/drivers` and gives each profile's manufacturer,
  model and kind.
- The storm charge recovery file records the driver that started a session;
  a session the `srne` driver started is accepted by the profile engine,
  which keeps its state keys.
- `heliodash profile export` writes a resolved profile, bases merged in,
  since there are no Go drivers to export from. A test checks that every
  built-in profile survives the export unchanged.
- DRIVERS.md is removed; what users need from it is in PROFILES.md.
- At the owner's request, `grid_charge` is on all three SRNE profiles, not
  only `srne/asp_sh3`: storm charge is HelioDash's emulation on timed utility
  charging, which every model has. `srne/asp` checks `grid_voltage`, its
  only phase; the driver's three-phase check would never pass there. The
  equivalence test covers all three, with the single-phase grid check
  tested on its own.

## Verification

1. Catalog equivalence: a test builds each SRNE catalog from the Go driver and
   from the YAML profile and compares every point field, before the Go driver
   is removed. The YAML files start as `heliodash profile export` output.
2. The SRNE tests of write rules, unlock, clock, derived values and grid charge
   are ported to run against the YAML profiles, with the same cases.
3. Home Assistant discovery for an SRNE device is compared before and after:
   the same entities, IDs and payloads.
4. On the user's two ASP inverters: full poll, a write behind the unlock, a
   rejected threshold write, clock sync and drift, history continuity across
   the upgrade. `asp_sh3` and `hesp_sh3` remain without hardware checks, as
   now.

## Steps

1. Schema 2 parser: `vendor/model` names, `extends`, `abstract`, `remove`,
   `max_read_words`; built-in profiles moved to vendor folders; SRNE
   catalogs exported to YAML; equivalence test.
2. `write_prepare` and `write_rules` in the profile engine, with the ported
   tests.
3. `clock` and `compute`.
4. `grid_charge`; storm charge manager talks to the profile engine.
5. Configuration without `driver`; panel device settings choose only a
   profile; docs (PROFILES.md, DEVICES.md, examples; DRIVERS.md becomes part
   of PROFILES.md).
6. Remove `internal/drivers/srne`, the driver registry and the `driver`
   interfaces that only it implemented.

Steps 1 and 2 can ship alone; `write_prepare` with `timeout_ms` may land in
v0.5.0 on the SRNE driver first.

## Open questions

None at the moment. Decided: no drivers; `vendor/model` names with the folder
of the register map's vendor; user profiles may extend built-in ones.

## Step 6, as built

- `internal/drivers/srne` and the driver registry are removed. Every
  optional interface in `internal/driver` is implemented by the profile
  engine, so none went with them; `Driver.Name` stays, as the storm charge
  recovery file records it.
- The SRNE driver's tests run against the profiles in
  `internal/drivers/modbusprofile/srne_*_test.go`, through small helpers
  in `srne_shim_test.go`, the ASP read plan inside the checked blocks
  included. Tests that differed from the driver only by its API, such as
  profile name normalisation, were adapted.
- The tests that compared profiles with the driver went with it. Their
  catalogs, write rules, unlock, computes and clock are covered by the
  ported tests; storm charge by golden files in `testdata`, written while the
  driver existed and checked against it: they match except the wording of a
  few error messages and, on `srne/asp`, the grid check on its one phase.
