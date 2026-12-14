# Hardware drivers

SolarGo keeps everything it knows about a hardware family in a driver. The
core (polling, state, MQTT, HTTP and automations) talks only to the contracts
in [`internal/driver`](../internal/driver) and never to vendor register
addresses.

## Selecting a driver

```yaml
device:
  driver: srne          # registry name of the driver; empty means srne
  inverter_type: spi_h3p # hardware profile, validated by the driver
```

The service refuses to start, and the web panel refuses to save, a
configuration whose driver or profile is unknown.

## Available drivers

| Driver | Profiles | Features |
|---|---|---|
| `srne` | `single_phase`, `spi_h3p`, `hesp_sh3` | `clock`; `storm_charge` on `spi_h3p` |

## The contract

Every driver implements `driver.Driver`:

- `Name`, `Profile` and `Info` identify it;
- `Catalog` lists its data points as `registers.Register` values. Points
  that represent a [canonical metric](METRICS.md) set `Canonical`;
- `CriticalFastIDs` lists the points read on every fast poll cycle;
- `Features` lists optional, vendor-neutral capabilities, such as `clock` or
  `storm_charge`. The UI and MQTT discovery show a feature only when the
  driver offers it.

Optional behaviour lives in separate interfaces. The core checks for them with
a type assertion, so a driver implements only what its hardware needs:

| Interface | Purpose |
|---|---|
| `WritePreparer` | protocol step before every write, such as an unlock command |
| `WriteValidator` | cross-point rules checked before a write is sent |
| `ClockController` | read and set the device clock |
| `GridChargeController` | storm charge: capture, apply and restore grid-charge settings, check the grid and faults |
| `RetiredPointsProvider` | points to remove from Home Assistant discovery |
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
   }
   ```

4. Import the package for its side effect in `internal/app/app.go`.
5. Add tests for the catalog, profiles and every optional interface, using
   the SRNE tests in [`internal/drivers/srne`](../internal/drivers/srne) as a
   reference.

## Current limits

These parts still assume the SRNE driver and will move behind the driver
contract in later steps:

- the polling engine speaks Modbus only, through holding registers;
- storm charge caps the grid charge current at 120 A for every driver, and
  treats the `modbus` service status as the device connection;
- the web panel's profile selector lists the SRNE profiles, and its settings
  view and the Home Assistant dashboard's configuration section list SRNE
  settings.
