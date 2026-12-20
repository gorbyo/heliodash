# Hardware drivers

HelioDash keeps everything it knows about a hardware family in a driver. The
core (polling, state, MQTT, HTTP and automations) talks only to the contracts
in [`internal/driver`](../internal/driver) and never to vendor register
addresses.

## Selecting a driver

Each device names its driver and profile:

```yaml
devices:
  - id: inverter
    bus: main
    slave_id: 1
    driver: srne     # registry name of the driver; empty means srne
    profile: asp_sh3 # profile within the driver, validated by the driver
```

The service refuses to start, and the web panel refuses to save, a
configuration whose driver or profile is unknown. Several devices may use
different drivers; see [DEVICES.md](DEVICES.md).

## Available drivers

| Driver | Profiles | Features |
|---|---|---|
| `srne` | `asp`, `asp_sh3`, `hesp_sh3` | `clock`; `storm_charge` on `asp_sh3` |
| `modbus` | YAML profiles named `vendor/model`, built in or in `profiles/<vendor>/` next to the config; see [PROFILES.md](PROFILES.md) | none |

`GET /api/v1/drivers` lists the drivers and the profiles each can open.

Prefer a [Modbus profile](PROFILES.md): it covers reads, writes, computed
values, writes before every write such as an unlock, rules between settings
and clock control. Write a driver in Go only when a device needs storm
charge, which profiles do not have yet.

## The contract

Every driver implements `driver.Driver`:

- `Name`, `Profile` and `Info` identify it;
- `Catalog` lists its data points as `registers.Register` values. Points
  that represent a [canonical metric](METRICS.md) set `Canonical`. A point's
  `Table` selects holding (function code 3) or input (function code 4)
  registers;
- `CriticalFastIDs` lists the points read on every fast poll cycle;
- `Features` lists optional, vendor-neutral capabilities, such as `clock` or
  `storm_charge`. The UI and MQTT discovery show a feature only when the
  driver offers it.

Optional behaviour lives in separate interfaces. The core checks for them with
a type assertion, so a driver implements only what its hardware needs:

| Interface | Purpose |
|---|---|
| `WritePreparer` | protocol steps before every write, such as an unlock command; a step that may get no answer runs with a shorter bus timeout through the function it is given |
| `WriteValidator` | cross-point rules checked before a write is sent |
| `ClockController` | read and set the device clock |
| `ClockSyncLimiter` | how far off a clock a sync may correct; 15 minutes without it |
| `GridChargeController` | storm charge: capture, apply and restore grid-charge settings, check the grid and faults |
| `ReadPlanner` | lets one read span unused registers between points |
| `TelemetryDeriver` | driver-specific synthetic values computed from telemetry |

## Storm charge

`internal/stormcharge` owns the session: validation, timeout, target SOC,
persistence in the crash-recovery file, and the decision to restore. The
driver's `GridChargeController` owns every device step:

- `CaptureGridCharge` returns a `GridChargeState`, a map whose keys the driver
  chooses. It is saved in the recovery file, so the driver must accept the
  generic types a YAML round trip produces.
- `ApplyGridCharge` and `RestoreGridCharge` change the device; restore should
  attempt every step and report all failures together.
- `CheckGridAvailable`, `ActiveFault` and `GridChargeCurrentLimit` read
  telemetry.

Starting a session needs the `storm_charge` feature. Restoring needs only the
interface and the same driver that started the session, which the recovery
file records, so a session can always be undone.

## Adding a driver

1. Create a package under `internal/drivers/<name>`.
2. Implement `driver.Driver` and the optional interfaces your hardware needs.
   Map points to [canonical metrics](METRICS.md), converting units and signs
   where needed; `metrics.ValidateCatalog` checks the mapping in tests.
3. Register it from `init`:

   ```go
   func init() {
       driver.Register("name", func(profile string) (driver.Driver, error) {
           return New(profile)
       })
       driver.RegisterProfiles("name", Profiles) // for the web panel
   }
   ```

4. Import the package for its side effect in `internal/app/app.go`.
5. Add tests for the catalog, profiles and every optional interface, using
   the SRNE tests in [`internal/drivers/srne`](../internal/drivers/srne) as a
   reference.

## Current limits

These parts still assume the SRNE driver and will move behind the driver
contract in later steps:

- the polling engine speaks Modbus only;
- storm charge caps the grid charge current at 120 A for every driver, and
  treats the `modbus` service status as the device connection;
- the web panel's settings view and the Home Assistant dashboard's
  configuration section list SRNE settings.
