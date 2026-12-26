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

### Outages

Each time without grid power is kept for good as an event in the same
database: its start and end, the system battery's state of charge at both,
and whether an outage source had it scheduled, up to 30 minutes ahead of the
schedule counting as scheduled. Whether the grid is there is told as in
[DEVICES.md](DEVICES.md#is-the-power-on). Events are few, so they are
written at once and synced to the disk, not every 10 minutes.

An outage goes on across a restart of HelioDash. When the grid came or went
while HelioDash was off, the time is taken from the last minutes of the
history and marked approximate. An outage that began and ended while
HelioDash was off is not seen.

On the first start with this feature, the outages of the kept minutes are
worked out from the grid voltage, to the minute. Whether those were
scheduled is not known.

### Storm charges

Each storm charge session is an event too: what started it (by hand, the
night plan or the plan before an outage), its target, start and end, the
state of charge at both, and how it ended. The last session before this
version is taken over from the session file. A planned start that keeps
failing is recorded once. A session stopped by a device fault says so in
general; the fault's point and code are shown to the owner only.

### Device faults and silences

A device that reports a fault, by the points its profile names in
[`faults`](PROFILES.md#faults), and a device that does not answer for more
than 5 minutes are events too. A fault that goes for less than 5 minutes and
comes back is one event. The entry says which device had a fault and for how
long; the codes, which HelioDash does not explain, are shown beside it. A
guest sees neither kind.

## Audit log

Every write to a device is recorded with its time, the setting, the previous
and the new value, what asked for it (the panel, MQTT, a storm charge or the
automatic clock correction) and how it went:

- `confirmed`: read back as written;
- `sent`: an action, which cannot be read back;
- `not_sent`: refused before anything was sent, such as a value out of range
  or a write in the information mode;
- `failed`: the device did not answer, or did not take the value;
- `followed`: not written, but changed by the device along with another
  setting.

A changed setting of HelioDash is recorded too, by its path in `config.yaml`;
of a password, token or key only that it changed. A `config.yaml` edited by
hand is not seen, nor is a setting changed on the device itself.

The latest 10,000 entries are kept, in the `changes` table of `history.db`.
The History tab shows those of the last 31 days: all of them for the system,
or those of the chosen device. A guest does not see them.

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
- the events of the last 31 days: outages, storm charges, device faults and
  silences, with the number, total
  and longest of this month's outages, for the system view; the charts shade the times without the grid;
- the energy of each day: PV, load and grid import as bars, grid export and
  battery charge and discharge in the tooltip and the table.

The tab opens on the system view each time; a chosen device stays until the
panel is loaded again, and the headings then name it. In the custom and
counter [battery modes](DEVICES.md#battery-modes) an inverter only guesses its
state of charge from the voltage: its chart says so, and the system view has
the level HelioDash goes by.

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

`GET /api/v1/events?from=&to=`

- `from`, `to`: as above, by default the last 30 days.

It gives the events that lasted at some time between the two, the latest
first: `id`, `kind` (`outage`, `charge`, `fault` or `offline`), `source`
(`system`, or the device's ID), `start` and `end` in
Unix seconds, `end` null while it lasts, and, where known, `startSoc`,
`endSoc`, `startApprox` and `endApprox`. An outage has `planned`; a charge
has `trigger` (`manual`, `night`, `outage`), `targetSoc` and `result`
(`reached`, `reached_voltage`, `timeout`, `cancelled`, `grid_lost`,
`device_lost`, `start_failed`, `fault`, `error`), and for the owner, not a
guest, `detail`. The kinds `fault` and `offline` have `name`, the device's
name, and `fault` its codes in `detail`; a guest does not get them.

`GET /api/v1/changes?source=&from=&to=&limit=`

- `source`: a device ID, or `system` for HelioDash's own settings; without
  it, all;
- `from`, `to`: as above, by default the last 30 days;
- `limit`: at most how many, 1-2000, default 200.

It gives the [audit log](#audit-log), the latest first: `id`, `time` in Unix
seconds, `kind` (`write` or `config`), `source`, `origin` (`panel`, `mqtt`,
`storm_charge`, `clock_sync`), `item`, and, where known, `device`, `name`,
`old`, `new`, `unit`, `result` and `detail`. A guest gets 403.

These endpoints answer 404 when the history is turned off.
