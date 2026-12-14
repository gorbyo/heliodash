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
- `Catalog` lists its data points as `registers.Register` values;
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
| `RetiredPointsProvider` | points to remove from Home Assistant discovery |

## Adding a driver

1. Create a package under `internal/drivers/<name>`.
2. Implement `driver.Driver` and the optional interfaces your hardware needs.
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
- storm charge in `internal/stormcharge` uses SRNE register IDs and the SRNE
  timed-charge schedule;
- derived telemetry in `internal/state` is computed from SRNE point IDs;
- the web panel's profile selector lists the SRNE profiles.
