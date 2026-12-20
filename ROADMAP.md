# Roadmap

What is planned next. Finished work is in [`CHANGELOG.md`](CHANGELOG.md).

## Next release: v0.7.0, every device in YAML

Done and running on the author's system, waiting for the release. SRNE
inverters are described by YAML profiles, like the BMSes and meters, and the
Go driver is gone: one engine for every device, and a new inverter family
without new code. What the SRNE driver did in code is now vendor-neutral
blocks that a profile switches on: profiles that extend others, the unlock
before writes, rules between settings, settings that need a mode, clock
control, computed points and managed grid charging. No expression language
in profiles. A device selects only a profile, named `vendor/model`, and a
configuration that still names a driver or an old profile name is refused
with the replacement in the message. The design is in
[docs/design/profile-schema-2.md](docs/design/profile-schema-2.md), the
upgrade steps in [docs/PROFILES.md](docs/PROFILES.md), "Upgrading from v0.6".

Storm charge in this release, all verified on a single-phase SRNE ASP:

- on every SRNE profile, with the charger source priority set to Hybrid
  for the session;
- on `srne/asp` without the time slots: timed charging and discharging
  off, the output on Solar, Utility, Battery;
- with BMS communication it stops at the target SOC; without it, once the
  battery has held the boost charge voltage for five minutes;
- a write that gets no answer is read back and sent once more;
- the default timeout is 4 hours.

## After v0.7.0: storm charge on a schedule

Planned, without a release number yet. Storm charge already charges the
battery from the grid to a target state of charge and restores the settings
afterwards; what is missing is starting it by itself. Both items below add a
trigger and reuse the same session, with its limits, timeout and rollback.

- **Outage schedules.** Read the planned power outage schedule for the
  user's queue (YASNO, DTEK and the regional utilities in Ukraine), show the
  next outage in the panel and in Home Assistant, and start a storm charge
  far enough ahead of it to reach the target in time. A source is a small
  provider that can be switched off; without internet access HelioDash keeps
  working with the last schedule fetched, and a manual session still works.
- **Night tariff.** A two-zone tariff, day and night, with the price of each
  zone, and the cost of the energy taken from the grid per day and month from
  the history. Night charging is a storm charge in the night zone, started
  late enough to finish by its end, with the target raised to 100% when the
  schedule shows an outage in the next 24 hours.
- **Every inverter on the shared battery.** Storm charge manages one
  inverter, `storm_charge.device`. When others share its battery, they keep
  feeding their load from it: on the author's system one ASP charged at
  78 A while the other drew 48 A, so the battery got 31 A and did not reach
  the voltage target before the timeout. The session also switches the
  other inverters on the system battery to carry their load from the grid
  (output Solar, Utility, Battery on SRNE), and restores them with the
  charging one. The progress and the voltage stop follow the system
  battery, from the BMS when there is one.

## Battery runtime

Planned, without a release number yet; it does not depend on v0.7.0.
Estimate how long the system battery lasts at the present load, down to the
inverter's low state of charge cutoff, and while it charges, how long it
takes to reach full. The load is averaged over the last half hour so that a
kettle does not swing the estimate. The remaining energy comes from the
remaining capacity the BMSes report, or, when there is no BMS, from the
state of charge and a battery capacity set in the configuration. The
estimate is shown in the panel and published to Home Assistant. With outage
schedules it also tells whether the battery lasts through the next outage.

## Ampere-hour counter without a BMS

Planned, without a release number yet. A battery without a BMS link has
only the inverter's state of charge, which is guessed from the voltage and
jumps with the load. HelioDash will count ampere-hours from the battery
current the inverter reports, against a battery capacity set in the
configuration, and reset the count to full when the inverter ends a charge
in the float stage. The count survives a restart, and after an unclean stop
it is marked as approximate until the next full charge. It gives a state of
charge in the panel and in Home Assistant, and the battery runtime and storm
charge use it when no BMS reports one. It only reads: it writes nothing to
the inverter. The inverter's current sensor misses small currents, so the
count may need a correction from the power balance of grid, PV and load.

## Automatic clock correction

Planned, without a release number yet. Today the drift sensor and the sync
button keep the inverter clock right only through a Home Assistant
automation. HelioDash will do it by itself: when a device with the `clock`
feature drifts further than a limit set in the configuration, it syncs the
clock with the same checks as the button, which refuses a missing time zone
and a clock more than 15 minutes off. It syncs only while the host clock is
synchronised by NTP, as the kernel reports it, so a host that lost its time
does not spread it to the inverters. Off by default; each sync is logged.

## Information and full modes

Planned, without a release number yet. HelioDash gets two modes, set in the
configuration and in the panel's settings:

- **Information** (the default): what the installation does, without raw
  data or control. The panel shows the dashboard, the device views and the
  history, but not the raw Modbus data, the controls or the settings that
  write to devices. Writes are refused by the service itself, from the API
  and from MQTT command topics, not only hidden in the panel. Storm charge
  and the clock sync are controls, so they are not offered either.
- **Full**: everything there is today. Switching to it shows a warning that
  wrong settings can damage the battery or the inverter, or void its
  warranty, and asks for confirmation.

Home Assistant gets the entities of the mode: in information mode the
sensors of canonical metrics and the device's status, without raw register
sensors, controls (numbers, selects, switches, buttons, texts) or storm
charge. A change of mode publishes the new set and removes the discovery of
the entities the mode leaves out, so Home Assistant does not keep stale
ones. The generated Home Assistant dashboard follows the mode.

Open question: a configuration from before this feature has no mode, so it
would start in information mode and lose its controls in Home Assistant
until full mode is chosen; the release notes must say so.

## Hardware verification

Profiles that are written from the vendor documents but not yet checked on a
device:

- `seplos/bms_v3` on a single pack (the parallel group profile is verified),
- `eastron/sdm120` meter,
- `srne/asp_sh3` additions made on single-phase units, which need a
  three-phase unit to confirm,
- storm charge on `srne/hesp_sh3`, and on `srne/asp_sh3` since it sets the
  charger source priority to Hybrid; both still enable the timed charge
  window, and whether the `srne/asp` recipe without time slots works there
  is to be checked,
- on `srne/asp`, that the output on Utility alone does not charge from the
  grid with the charger on Hybrid: seen once, to be checked again by hand.

## Quality

- Tests for `cmd/*` and `internal/serialdetect`.
- Checks of the web panel beyond syntax, such as that every interface string
  has a Ukrainian translation.

## Ideas

Not planned yet; open an issue to discuss.

- Restore of a configuration backup from the panel, and backup and restore
  of the history. Saves from the panel already back up `config.yaml`.
- Home Assistant entity names in a chosen language, with entity IDs kept in
  English.
- CSV export of the history.
- Alerts through MQTT and Home Assistant: low state of charge, grid loss,
  device offline.
- An API token for scripts, next to the panel password.
- More hardware families through new drivers or Modbus profiles.
