# HTTP API

The web panel uses this JSON API; it can change between releases.

## Endpoints

- `GET /healthz`
- `GET /api/v1/auth`
- `POST /api/v1/auth/setup`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`
- `POST /api/v1/auth/password`
- `POST /api/v1/auth/guest`, with `{"password": ""}` to turn guest access off
- `GET /api/v1/status`
- `GET /api/v1/config`
- `PUT /api/v1/config`
- `GET /api/v1/serial/ports`
- `GET /api/v1/profiles`
- `GET /api/v1/profiles/own` (your own profiles, with those removed that can
  be restored)
- `GET /api/v1/profiles/text?name=` (the YAML of a profile; a built-in one
  comes with its bases merged in; `&previous=true` gives your own before its
  last change)
- `POST /api/v1/profiles/check` and `POST /api/v1/profiles/apply` (JSON:
  `action` is `save` or `remove`; `name`; `text` to save;
  `replaceBuiltIn`, which a profile with the name of a built-in one needs).
  `forever` with `remove` keeps no version to restore, and deletes the one kept
  of a profile removed before. Both answer with what the change does; the first saves nothing. In the full
  mode only
- `POST /api/v1/connection/test` (JSON: `bus`, as in the configuration, and
  optionally `device` with `slaveId` and `profile`; saves nothing and only
  reads. `result` is `ok`, `partial`, `mismatch`, `no_answer` or
  `not_connected`; the owner's)
- `GET /api/v1/access` and `PUT /api/v1/access` (JSON: `scope`, `local` or
  `network`, and `port`): where the panel listens. A change takes effect after a
  restart, `restart` says that one is due; refused where `managed` names a
  container or the add-on; the owner's
- `GET /api/v1/registers?device=&address=&count=&table=` (reads up to 64
  registers of a device; `address` is decimal or `0x…`, `table` is `holding`,
  the default, or `input`; the owner's)
- `POST /api/v1/registers/{id}/write`
- `GET /api/v1/storm-charge`
- `PUT /api/v1/storm-charge/settings`
- `POST /api/v1/storm-charge/start`
- `POST /api/v1/storm-charge/cancel`
- `GET /api/v1/inverter/clock`
- `POST /api/v1/inverter/clock`
- `POST /api/v1/inverter/clock/sync` (sets HelioDash's own time)
- `GET /api/v1/history`
- `GET /api/v1/history/energy`
- `GET /api/v1/events`
- `GET /api/v1/changes`
- `GET /api/v1/diagnostics` (plain text, the file of
  [Tools → Diagnostics](PANEL.md#diagnostics-file); the owner's)
- `GET /api/v1/backup` (a `.tar.gz` of the configuration, the user's profiles,
  the battery counter and the history; without passwords, keys and tokens
  unless `?secrets=1`; the owner's)
- `POST /api/v1/backup/check` (the archive as the body; checks it whole,
  changes nothing and returns its `id` and what it holds; the owner's)
- `POST /api/v1/backup/restore` (`{"id": "..."}` of a checked backup; HelioDash
  restarts with it in information mode; refused during a storm charge; the
  owner's)
- `GET /api/v1/backup/restore` (how the last restore went, `null` without one
  since HelioDash was started; the owner's)
- `GET /api/v1/tariff/cost`
- `GET /api/v1/outages`
- `GET /api/v1/outages/options`
- `PUT /api/v1/outages/expected`
- `GET /api/v1/notifications`
- `POST /api/v1/notifications/test`
- `POST /api/v1/notifications/telegram/chats`
- `GET /api/v1/homeassistant/dashboard`
- `POST /api/v1/homeassistant/dashboard`

## Devices

`/api/v1/status` returns runtime service state, the configured devices, the
combined system metrics and the telemetry of one device. It, the register
write and the clock endpoints take `?device=<id>` and otherwise address the
first device. The history endpoints are described in
[`HISTORY.md`](HISTORY.md).

## Access

Every endpoint but `/healthz` and `/api/v1/auth*` needs the session cookie
that a login sets, and answers 401 without it. A guest's login may only read
the status, the configuration without addresses or secrets, the profiles,
the history, the grid cost, the outages and the storm charge state, and gets
403 for the rest. After five wrong passwords in
a row an address waits a minute, then twice as long after each further one, up
to 15 minutes.
