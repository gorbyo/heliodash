# History

HelioDash keeps the history of the [canonical metrics](METRICS.md) of every
device and of the system view in a SQLite database, and the web panel's
History tab draws it.

## What is kept

Every 10 seconds HelioDash takes the latest canonical values of each device
and of the system view, and averages them over each minute. A value older
than three slow poll cycles (at least two minutes) is left out, so a device
that stopped answering does not record its last reading as current. A total
energy counter that reads 0 is also left out: that is a failed read.

| Resolution | Kept |
|---|---|
| Minute averages | 30 days, `history.minute_retention_days` |
| Hourly average, minimum and maximum | for good |

The database holds one row per metric and hour: the hour's 60 minute
averages in a compact block, and the hour's statistics. Once an hour has
passed the retention period, its minutes are dropped and its statistics
stay. With five devices this comes to roughly 30 MB for the minute data and
50-60 MB a year of hourly data.

The minutes are written to the database every 10 minutes and when
HelioDash stops, not each minute: every write rewrites a page of each
metric, and on an SD card that wears it out. The panel and the API see the
minutes not yet written too. A host that loses power loses at most the last
10 minutes of history.

## Configuration

```yaml
history:
  # disabled: true        # turn the history off
  # path: /var/lib/heliodash/history.db   # default: history.db next to config.yaml
  # minute_retention_days: 30
```

All three settings take effect on restart. If the database cannot be
opened, HelioDash logs `history off` and runs without history.

In Docker the database is `data/heliodash/history.db`; with the systemd unit,
`/etc/heliodash/history.db`. Back it up with the configuration. SQLite keeps
two more files next to it while running, `history.db-wal` and
`history.db-shm`.

## Web panel

The History tab shows, for the system view or one device, over the last 24
hours, 7 days or 30 days:

- PV, load and grid power;
- battery power and state of charge, each in its own chart;
- the energy of each day: PV, load and grid import as bars, grid export and
  battery charge and discharge in the tooltip and the table.

Hovering a chart shows the values at that time or of that day. A day is the
browser's local day.

## HTTP API

`GET /api/v1/history?source=system&metrics=pv_power,battery_soc&from=&to=&points=`

- `source`: `system` (the default) or a device ID;
- `metrics`: 1 to 24 canonical metric IDs, comma-separated;
- `from`, `to`: Unix seconds or RFC 3339 times; by default the last 24 hours;
- `points`: at most how many points per metric, 10-5000, default 720.

The answer gives each metric's unit and `[time, value]` points, time in Unix
seconds at the start of each step. The step is the shortest round length
(1, 2, 5, 10, 15 or 30 minutes; 1, 2, 3, 6, 12 or 24 hours) that keeps
within `points`; steps without data are left out. Minutes past the
retention period come from the hourly averages.

`GET /api/v1/history/energy?source=system&days=14&tz=Europe/Kyiv`

- `days`: the last 1-400 days, today included, default 14;
- `tz`: the IANA time zone whose midnights start the days, by default the
  server's.

For each day it gives the increase of the total energy counters in kWh:
`pv_energy_total`, `load_energy_total`, `grid_import_energy_total`,
`grid_export_energy_total`, `battery_charge_energy_total` and
`battery_discharge_energy_total`, where the source has them. A device's
increase is its counter's highest minus its lowest value in the day. The
system's is combined from the devices' by the rules of the system view, so
a device that drops out for a moment does not make the system totals jump.

Both endpoints answer 404 when the history is turned off.
