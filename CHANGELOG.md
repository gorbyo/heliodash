# Changelog

All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog and the project uses Git tags for releases.

## [Unreleased]

### Added

- An installer for 64-bit Windows 10 and later, built by
  `scripts/windows-installer.sh`. HelioDash runs as a service, from the start of
  the computer and with nobody signed in, and the installer updates it in place.
  Both programs carry their icon, name, version and author.
  A taken port is replaced by a free one, in an existing installation only
  after a question. The settings and the history are kept apart from the program, and the
  uninstaller asks before it deletes them. See
  [DEPLOYMENT.md](docs/DEPLOYMENT.md#windows).
- Smart BMSes of JBD (Jiabaida) in their own protocol, read only: profiles
  `jbd/bms` for any number of cells and `jbd/bms_16s`. Over a serial port, a
  transparent TCP gateway or Bluetooth, one BMS on a bus; not the UP series. Written from
  JBD's document and not yet tried on a real BMS.
- JK (Jikong) BMSes of the JK-PB series over RS485, read only: profile `jk/pb`
  for 16 cells, written from Jikong's document and read on a JK-PB2A20P.
- Linked JK-PB batteries: profile `jk/pb_listen`. The first battery polls the others
  on the line that links them, so HelioDash sends nothing there and takes the
  values of each from what they say. The slave ID is the address of the DIP
  switches, and 0 is the first battery.
- Linked Seplos BMS V3 packs over a cable: profile `seplos/bms_v3_listen`. The
  first pack asks the others on the line that links them and tells its own values
  there too, so HelioDash sends nothing and hears each pack: an RS485 port, no
  Bluetooth. Checked on two POLO L packs.
- Each battery of a group with RFN BMSes, such as GSL Energy's: profile
  `rfn/bms_pack`, on the line that links them. So far only the group was seen,
  whose cells, temperatures and cycles are the means of its batteries. HelioDash
  hears what the others answer to the first battery, and asks that one for its
  values once a minute, in a pause of the line. The group's tab compares them.
- The same batteries over one cable, in the CAN/RS485 port of the first one:
  profile `rfn/bms_battery` asks each of them for its values and its limits of
  the current. Over Modbus that port gives the group only.
- PACE BMSes over RS485 in the protocol PACE_MODBUS, read only: profile
  `pace/bms` for 16 cells. Written from PACE's document, whose registers are
  those of the verified `rfn/bms`, and not yet tried on a real BMS.
- PACE BMSes in their own ASCII protocol, version 2.5, over RS232 or RS485, read
  only: profiles `pace/ascii` for any number of cells and `pace/ascii_16s`. The
  RS485 protocol of the BMS can stay as the inverter needs it. The master tells
  of the other batteries on RS232. Written from PACE's documents and not yet
  tried on a real BMS.
- SRNE HESP single-phase hybrid inverters, read only: profile `srne/hesp`. Written
  from SRNE's protocol and not yet tried on a real inverter.
- SANDISOLAR SD-4862W single-phase off-grid inverters over RS485, read only: profile
  `sandisolar/offgrid`. Written from a protocol document that names no maker and
  not yet tried on a real inverter.
- `request_pause_ms` in a profile: the least time between requests, for devices that
  need a rest. A profile may also compute a metric HelioDash derives itself, such
  as the battery power from separate charge and discharge.
- Off-grid inverters of Voltronic Power that speak protocol 30 (PI30), read only,
  over their USB port or RS232: profiles `voltronic/pi30` for the Axpert KS, MKS
  to MKS IV, V, HS, MS and MSX and the PIP-GK and PIP-MK, `voltronic/pi30_king`,
  `voltronic/pi30_vm` for the VM III and VM IV, and `voltronic/pi30_max` for the MAX
  and MAX II with up to two PV inputs. Newer models also tell their energy
  totals. Written from Voltronic's documents and not yet tried on a real
  inverter.
- `optional: true` in a profile marks a point that only some models have: a
  device that refuses it is not at fault, and the point is left out.
- `read_only: true` in a profile takes every way to write out of it, the ones of
  its base too.
- HESP SH3: the grid operating mode 3, anti-backflow at the AC input, is shown by
  its name. HelioDash does not set it. A setting is no longer written past its
  `max` when its values have names.
- Profiles can read one byte of a register: types `uint8_high` and `uint8_low`.
- A battery read on its own can be part of a battery group (`part_of`): it is
  read once a minute, is not counted twice and stays out of MQTT and Home
  Assistant. The group's tab compares its batteries side by side. "Add
  the group's batteries" in Settings fills them in where the group knows them,
  as a Seplos one does (`group_members` in a profile).
- A battery group computed by HelioDash, for batteries of one model whose BMSes
  report no group, such as linked Seplos or JK ones that are listened to: "Join
  batteries into a group" in Settings, or the profile `heliodash/battery_group`.
  The system, MQTT and Home Assistant get the group in place of its batteries,
  and its tab compares them.
- The tab of a group whose batteries are read one by one no longer shows the
  cells its BMS gives for the group, which are means; RAW data has them.
- The Battery Groups panel and the group's tab say whether the batteries inside
  a group work evenly: their charge, shares of the current, cells and
  temperatures. The tab's table marks what differs, and "Cells" lists
  every cell of the batteries.
- Settings → General → Access to the panel chooses whether the panel opens on this
  computer only or from the home network too, and its port. It refuses a port that
  is taken. It replaces "HTTP listen address", which took any text and could
  leave HelioDash without a panel after the next start.
- "Sync now" at the inverter's clock in Controls sets it to HelioDash's own time.
  The time taken in the form was seconds old by the time it was written.
- A message when a charge at night or before an outage was cut short and cannot go
  on for 30 minutes though the power is on, such as with the inverter's own breaker
  off. It belongs to the messages on grid charging.

### Changed

- The panel password and guest access moved from Settings → General to a tab of
  their own, Settings → Security.
- Settings → Devices groups the devices into inverters, batteries and meters, and
  the list of manufacturers the same way. Once saved, the device tabs follow
  that order. The RFN BMS stands under its own name, no longer under GSL Energy,
  in Home Assistant too.
- The version at the bottom of the side menu is easier to see, and stays there
  when the menu is folded; a phone shows it at the bottom of the page. Its
  tooltip has the commit and the build date.
- The telemetry cards are more compact: smaller type, smaller still for a long
  value, and the time without the date for what was read today.
- Controls has the same tabs as Live data and History. Its System tab holds
  storm charge, which stood above every device.
- In Settings, a tab of its own holds the night charge, the charge before an
  outage and the device that charges. It says what each plan goes by, and in the
  information mode that nothing charges. The automatic correction of the clocks is no
  longer folded away.
- Live data opens on the whole system after a reload, as History does.
- The System tab has fixed places: the energy flows and the energy side by side and
  equally tall, under them the battery groups and the outages. The cards used to
  move to the other column with the schedule.
- The Ukrainian panel says in Ukrainian why a grid charge does not start and why
  settings are refused.
- Batteries are only read, in the full mode too. The built-in battery profiles
  never wrote; now a profile of your own with `kind: battery` that has writable
  points is refused with the reason, and HelioDash does not start with a device
  that uses one: remove `writable` from it before the update.
- The two Seplos models in Settings are named for what they read: one battery or
  a battery group.

### Fixed

- A network gateway that takes no more connections is named as such, in the device's
  status, the log and the connection test. Before, it looked like a garbled
  answer ("length in response header '31020'"), and the test of the connection
  alone passed.
- Batteries read on the line that links them through a network gateway, RFN and
  JK ones, stayed silent after the gateway was restarted, until HelioDash was
  restarted too. Now it connects again after 30 s without a byte.
- While the power is out and there is no schedule, the Outages card with "When will
  the power be back?" could take a minute to appear after the panel was opened.
- Test the connection can be stopped, and a change of the settings ends it. The
  button used to stay dead for up to half a minute when the address was
  wrong, even after it was corrected.
- The system efficiency in the panel counts what the battery gave beyond what it
  took: with new counters it came to several hundred percent. A value above 100%
  is no longer shown.
- A station whose inverters never read a grid, as one that is not connected to it,
  is no longer said to have an outage. One recorded there that still lasts is
  removed.

## [0.19.5] - 2027-01-01

### Fixed

- A charge at night or before an outage goes on after the connection to the inverter
  was lost for a moment, such as while a network switch restarts: 5 minutes after the
  inverter answers again, as it does after the grid was gone. Before, it stayed off
  until the next night or outage. The inverter's settings are still restored first.

## [0.19.4] - 2026-12-31

### Fixed

- A charge before an outage that goes on past the scheduled time, as the grid is
  still there, starts again after the grid was gone for a moment. Before, it stayed
  off until the next outage's charge. It still ends when the time it had from its
  start is over.
- A charge started by hand no longer makes the night's charge, or the one before an
  outage, be skipped when that is due: it starts after the running one, if the
  battery is below its target then. A charge you stop in the night still keeps the
  night's from starting.

## [0.19.3] - 2026-12-30

### Fixed

- The charge before an outage no longer stops at the scheduled time while the grid is
  still there: it goes on to its target, until the grid goes or for at most half
  as long again as it should take plus half an hour.
- An inverter's clock that shows the old time for a moment after it was set is
  read again, instead of reporting a correction that worked as failed.

## [0.19.2] - 2026-12-29

### Fixed

- HESP SH3: the boost, float and recharge voltages were shown at half their value,
  and a grid charge without a BMS link would have stopped too early by them. Found
  in SRNE's protocol, not on a real inverter.
- On a serial or USB connection a device's refusal of a request could pass for
  a garbled answer: the register reader then showed no answer in place of the
  refusal, and the link quality counted a damaged frame.
- The automatic clock correction waits for two reads in a row past the limit. An
  SRNE inverter now and then gives a clock a whole minute behind, and one such read
  was enough to set a clock that was right.

## [0.19.1] - 2026-12-27

### Fixed

- History opens on the whole system each time. It remembered the device chosen
  last in that browser, whose charts then passed for the system's.
- The charge chart of an inverter that only sees the battery voltage says that
  it is the inverter's estimate, and where to find the level HelioDash uses.
- The chosen device or section stands out in the panel's switches, and the
  charts of History name the device they are of.

## [0.19.0] - 2026-12-26

### Added

- Backup and restore in Settings → General: one file with the settings, your
  own profiles, the battery counter and the history, for a new machine or
  after a failed memory card. Passwords stay out unless you add them. The file
  is checked before anything changes, and HelioDash starts in information mode
  after a restore.
- HelioDash counts how each device's requests get through: a poll repeats a
  read that failed, so a noisy RS485 line or a weak Wi-Fi went unnoticed. The
  diagnostics file shows the last 24 hours by the hour.

### Changed

- The panel's menu has a new section, Tools, with what is needed now and then:
  RAW data, the register reader, own profiles and the diagnostics. The Home
  Assistant dashboard and its YAML moved to Settings → MQTT and Home
  Assistant, and the serial ports to Settings → Devices. Old links still work.
- Settings that most installations leave as they are fold under Advanced,
  which says how many of them differ from the default. The target and current
  of a charge plan show once the plan is on.
- The compose files say `heliodash` for the project, the service and the data
  directory, and `HELIODASH_*` for the variables in `.env`, instead of the
  former name. **A stack of an older version needs a move by hand before it
  updates its files**, see docs/DEPLOYMENT.md, "A compose stack named
  solargo". `docker run`, the add-on and running Quadlet units need nothing.

### Fixed

- A charge at night or before an outage that a power cut ended goes on once
  the grid is back, if there is time left. The rest of the night was lost.
- "No events yet" and "No changes yet" in History no longer wrap into a narrow
  column.
- A configuration that HelioDash creates itself publishes to MQTT under
  `heliodash`, not under the project's former name. Existing ones keep their
  topics.
- Values that cannot be, such as a state of charge of 248% that a BMS gave
  once, are dropped as they are read. The average of the station could pass
  the target and the charge of a night or before an outage be skipped, and
  charts and Home Assistant showed the value.

## [0.18.1] - 2026-12-26

### Fixed

- The charge at night and before an outage started too late when another
  inverter carries the house from the same battery: the plan counted on the
  whole charge current. It now takes off what the others draw.
- The night charge to 100% before a planned outage starts with the night
  instead of as late as possible: an outage that came two hours early left the
  battery at 77%.

## [0.18.0] - 2026-12-24

### Added

- MQTT availability of each device: `<device prefix>/availability` turns
  `offline` after 5 minutes without an answer, and Home Assistant shows that
  device's entities as unavailable instead of their last values. The other
  devices are not affected. Automations that use the entities of a device
  that may fall silent should expect `unavailable`.
- An MQTT will: when HelioDash or its host is gone at once, as after a power
  cut, the broker marks it `offline` within a minute, and Home Assistant shows
  its entities as unavailable instead of their last values. A restart of
  HelioDash by its own watchdog does not make them blink.

### Fixed

- A second restart within 5 minutes of one by the watchdog no longer takes up
  the devices' last answers from before the first.

## [0.17.1] - 2026-12-24

### Fixed

- A storm charge on an inverter without BMS communication stops at its target
  SOC when BMSes or the ampere-hour counter measure the state of charge, not
  only at the charge voltage. A session before an outage with a target of 85%
  charged on until its time ran out. A target of 100% still goes by the
  voltage.

## [0.17.0] - 2026-12-24

### Added

- Device profiles of your own in Settings → Devices, in the full mode: load a
  YAML file or start from a profile HelioDash has, check it, and use it
  without a restart. The check says which devices it reaches and lists every
  setting it lets HelioDash write, those new or changed first. Replacing a
  built-in profile needs a confirmation, the previous version is kept, and
  the audit log records each change. See `docs/PANEL.md`.
- Profiles for Deye low-voltage hybrid inverters, to read the basic telemetry
  and energy counters: `deye/sg_lp1` for the single-phase SUN-SG LP1 and
  `deye/sg_lp3` for the three-phase SUN-SG LP3. They come from Deye's
  protocol documents and are not yet verified on hardware; they write
  nothing.
- Test the connection, a button at every bus and device in Settings, before
  anything is saved: it says whether the gateway or port opens, whether the
  device answers and whether it has the registers of the chosen model, shows
  a few values to compare and what to check when something fails. It only
  reads, so the information mode has it too. Also
  `POST /api/v1/connection/test`; for the owner only.

### Changed

- An unknown field in a profile is named without the internals of HelioDash.

### Fixed

- A profile that changed under its name, but kept its number of points, now
  reaches Home Assistant and the computed values without a restart.

## [0.16.0] - 2026-12-24

### Added

- An audit log in the History tab: every write to a device, with its time,
  previous and new values, whether it came from the panel, MQTT, a storm
  charge or the clock correction, and whether the device confirmed it; and
  every changed setting of HelioDash. Also `GET /api/v1/changes`; for the
  owner only, see `docs/HISTORY.md`.
- A diagnostics file for bug reports and new device profiles, made with one
  button in Settings → General: the version, the state of the buses and
  devices, the values read with their raw registers, the latest faults and
  log lines, without passwords, keys, addresses, names or the location. The
  panel shows it first and sends it nowhere. Also `GET /api/v1/diagnostics`,
  see `docs/PANEL.md`.
- A register reader at the bottom of RAW data, for writing a device profile:
  reads up to 64 registers at any address of a device, names those the
  profile has, shows them as signed, 32-bit or text and marks what changed
  since the last read. It only reads, so the information mode has it too.
  Also `GET /api/v1/registers`; for the owner only.

### Changed

- The Energy card says "Import" next to "Export", without "Grid".

### Fixed

- A day that the queue schedule does not list yet is shown as "Schedule not
  out yet", not as a day without outages.

## [0.15.5] - 2026-12-24

### Changed

- The efficiency, being of all time, is the last row of the Energy card.

### Fixed

- The cost of the grid energy shows right after a start, not a minute later,
  and follows a changed tariff within seconds instead of 5 minutes.
- In the counter battery mode the state of charge no longer shows the
  inverters' own for the first 10 seconds after a restart, but the saved
  count.

## [0.15.4] - 2026-12-24

### Changed

- The System view shows the energy of today and of the month in one Energy
  card, a row a counter, with the efficiency and the cost, in place of the
  Today card and the Energy one under it. The losses are gone, being the
  other side of the efficiency; the battery's charge and discharge are in
  the inverter's tab and in the history, as are the totals of all time.
- The energy of the month so far is counted from the history, as
  `pv_energy_month`, `load_energy_month`, `grid_import_energy_month` and
  `grid_export_energy_month` of the API's `system` values. When the history
  begins within the month, `energyMonthSince` says when.
- The dates and hours of the planned outages and the column headings of the
  Energy card stand out more.

## [0.15.3] - 2026-12-24

### Changed

- The System view of the web panel takes less room. The battery groups stand
  under the energy flows as one row each, with the charge, current and
  temperature; a row opens the battery's tab, where the rest is. Today's
  energy stands under the outages, the outage operator's notice takes one
  line that opens, and the time to full is said once, at the top.
- The settings tint the buttons that add a bus or a device, move a device,
  scan the serial ports and reload the settings blue, and those that remove a
  bus or a device red. The storm charge device has a block of its own.
- Removing a bus or a device in the settings asks first, and names the
  devices that would be left without a bus.

### Fixed

- The guest access card in the settings no longer cuts off its text and
  fields in a narrow window, and offers to turn guest access off only when it
  is on.

## [0.15.2] - 2026-12-23

### Fixed

- A new container installation, the Home Assistant add-on included, starts in
  information mode as documented. The image's first configuration lacked
  `mode:`, so since 0.9.0 it started in full mode, with the controls on.
  Existing configurations are not changed: choose the mode in Settings →
  General.

## [0.15.1] - 2026-12-22

### Added

- The Telegram bot can write to several chats, such as everyone in the family.
  Each has its own queue and its last error in Settings → Notifications.
  `notifications.telegram.chat_id` from 0.15.0 still works.

### Changed

- HelioDash is licensed under `AGPL-3.0-only` alone: the offer of a separate
  commercial license (`COMMERCIAL.md`) is withdrawn. Nothing changes for those
  who use it under the AGPL. The contributor license agreement in
  `CONTRIBUTING.md` stays.

## [0.15.0] - 2026-12-22

### Added

- Outages are kept in the history: start, end, how long, the battery's state
  of charge at both, and whether the schedule had it. The History tab lists
  those of the last 31 days with this month's total, and shades them on the
  charts. The first start finds the outages of the last 30 days in the
  recorded grid voltage. `GET /api/v1/events` returns them.
- Storm charges are kept there too: what started each, the battery before and
  after, and how it ended.
- Device faults and devices that do not answer for more than 5 minutes are
  kept there as well, for the owner only. Profiles name the points that tell
  of a fault in `faults`.
- Notifications in Telegram, through ntfy, Gotify or another webhook, and as
  an event entity in Home Assistant: the power going out and coming back, a
  low battery, device faults, devices that do not answer, and how a storm
  charge ended. Without the internet they wait for up to 12 hours. They are
  set up in Settings → Notifications, see `docs/NOTIFICATIONS.md`.
- While the power is out, the Outages card takes the operator's notice for
  the address, or a time, and says whether the battery lasts until then. A
  notification tells when the power is not back 15 minutes after it was due.

### Fixed

- A storm charge that stopped at its charge voltage was shown as ended with
  an error when the first try to restore the settings failed.
- The restart after a device stops answering lost up to 10 minutes of the
  history of every device; they are written first now.

## [0.14.0] - 2026-12-22

### Added

- On the single-phase SRNE ASF and ASP, the charge limit voltage, the
  equalizing charge voltage, the boost charging time and the AC input range
  (APL or UPS) can be set from the panel and Home Assistant.
- The panel warns that the single-phase SRNE ASF and ASP change the float and
  equalizing voltages along with the boost voltage, and both are read again
  right after the write. A profile sets this with `also_changes`.
- On the single-phase SRNE ASF and ASP, a write that would put the switch to
  utility voltage at or above the switch to inverter voltage is refused.

### Changed

- Switched HelioDash prospectively from Apache-2.0 to dual licensing under
  GNU AGPL v3.0 only (`AGPL-3.0-only`) and a separate commercial license
  (`COMMERCIAL.md`), with brand/trademark terms (`TRADEMARK.md`), a
  contributor license agreement in `CONTRIBUTING.md`, attribution in the web
  panel footer, and upstream Apache-2.0 notices preserved in `NOTICE` and
  `LICENSES/Apache-2.0.txt`. The licenses of the Go modules in the binary
  are in `LICENSES/THIRD_PARTY.txt`, in the image and the archives too.
  Releases up to 0.13.3 remain under Apache-2.0.

## [0.13.3] - 2026-12-21

### Security

- In the Home Assistant add-on, the first panel password can no longer be
  set by whoever opens port 8080 first: only a Home Assistant administrator
  sets it, from the sidebar in Settings → General. Until then port 8080
  refuses logins and says where to set it.

### Changed

- With one device, the Home Assistant dashboard opens with that device's
  view, and the grid and outages view follows it.

### Fixed

- A dashboard card or badge whose visibility condition names an entity Home
  Assistant does not have is left out, not shown always; a section left with
  only its heading is left out too.

## [0.13.2] - 2026-12-21

### Changed

- The Home Assistant dashboard: the grid and the planned outage are badges
  at the top, showing when the power comes back during a planned outage and
  when the next one starts otherwise; the system's tiles have short names;
  the energy is in bars by hour and by day from the long-term statistics;
  the state of charge and the power have graphs of their own.

## [0.13.1] - 2026-12-21

### Added

- A Grid and outages view in the Home Assistant dashboard and in the HA
  config YAML: whether the grid is there, with a week's graph, the planned
  outage and weather warning, the tariff, and the before-outage and night
  charge plans. The first view opens with the grid and the next outage.

### Changed

- The note that HelioDash keeps the Home Assistant dashboard is a line in
  each view's header, not a section of its own.
- Dashboard sync names the entities Home Assistant does not have.

### Fixed

- The dashboard, and the YAML of HA config, gave storm charge cards to every
  device that can run it, while its entities exist on the one storm charge
  runs on: with two such devices, six cards pointed nowhere.

## [0.13.0] - 2026-12-21

### Added

- The Home Assistant add-on makes a dashboard in Home Assistant, *Solar
  station*, from HA config, with the entity IDs from Home Assistant's
  registry, and keeps it up to date (docs/HOME_ASSISTANT.md).

## [0.12.1] - 2026-12-21

### Changed

- The Home Assistant add-on keeps its files in its add-on config folder,
  seen as /addon_configs/<slug>/ in File editor, Samba and VS Code, instead
  of the hidden /data; the first start moves them over.

## [0.12.0] - 2026-12-21

### Added

- The Home Assistant add-on's panel in Home Assistant's sidebar (Ingress),
  with Home Assistant's login: an administrator gets full access, any other
  user a guest's (docs/HOME_ASSISTANT.md).

### Changed

- The panel uses relative paths, so it works under a path prefix, such as
  Ingress or a reverse proxy.

### Fixed

- The outage country list in English: building the country names failed
  in a panel without a translation locale.

## [0.11.0] - 2026-12-21

### Added

- Home Assistant add-on (docs/HOME_ASSISTANT.md): run as an add-on, with an
  empty broker HelioDash connects to the broker Home Assistant's Supervisor
  offers, such as the Mosquitto add-on, without saving its credentials.

## [0.10.2] - 2026-12-21

### Fixed

- History opened by a reload listed only the system, and lost the device
  chosen before: its list of devices was made before the status named them.

### Changed

- A guest no longer sees the battery groups: the battery shows as one, in
  the energy flows.

## [0.10.1] - 2026-12-21

### Fixed

- A guest's login no longer gets the station's addresses: the status gave
  each device's port, protocol and MQTT topics, the configuration's path and
  the error texts, which may hold addresses, and the outages gave the
  sources' errors, which may hold a calendar's URL. A guest gets the
  canonical metrics only, without the raw registers.

### Changed

- A guest sees the system as a whole: no device tabs, no efficiency and
  losses in Energy, and a dot for the services' state instead of the list
  of problems.

## [0.10.0] - 2026-12-21

### Added

- Whether the power is on, by the inverters' grid input voltage rather
  than the schedule: the System tab opens with a sentence on it and on how
  long the battery lasts, the energy flows mark a grid that is gone, and
  the Outages card says since when the power is off and sets that against
  the schedule. The system metrics `grid_available` and `grid_changed` carry
  it to Home Assistant. After a restart within an outage the time it began
  is taken from the history of the inverters' grid voltage.

### Changed

- The log of a charge that stops at the charge voltage says how close to
  it counts as reached and how long the battery must stay there, and when
  a dip starts that wait again, instead of a voltage below the goal that
  read as a failure.

## [0.9.1] - 2026-12-21

### Changed

- The history is written to its database every 10 minutes and on shutdown
  instead of each minute, about ten times less writing, which spares an SD
  card. The panel still shows the latest minutes; a host that loses power
  loses at most the last 10 minutes of history.

## [0.9.0] - 2026-12-21

### Added

- Information and full modes, in Settings → General or as `mode:` in the
  configuration. The information mode writes nothing to the devices: the
  panel has no controls or RAW data, there is no storm charge, night or
  before-outage charge or clock correction, the API and the MQTT commands
  refuse writes, and Home Assistant gets the sensors of the main metrics
  only, the other entities being removed from it. The full mode is
  everything, and turning it on asks to confirm the risk. A new
  installation starts in information mode; a configuration without `mode:`
  stays in full mode, so an update takes nothing away.
- A guest password, in Settings → General. A guest only looks at the
  dashboard, the history and the outages; the service refuses the rest to a
  guest and leaves the station's addresses and coordinates and the outage
  calendars' URLs out of the configuration it sends. Changing or removing it
  logs out the guests only.
- The panel can be put on a phone's home screen and opens full screen with
  its own icon: a web app manifest, PNG and maskable icons, an Apple touch
  icon and a service worker that keeps nothing offline.

## [0.8.1] - 2026-12-21

### Added

- How long before an outage the charge is meant to be done:
  `storm_charge.before_outage.finish_before_minutes` (15 by default), in
  Settings as Done before the outage. A schedule's times are approximate,
  so a larger one leaves room for an outage that comes early.

### Fixed

- The storm charge card's target SOC, current and safety timeout could
  only be saved by starting a session: a change went back to the saved
  value as soon as the field lost focus. The card has a Save button now,
  and changed values stay until saved or used.
- The Outages card's line on the battery and the charge before the outage
  could stay empty for up to a minute after the panel opened.
- The night and before-outage plans on the storm charge card name the
  night or the outage they are for, mark the start as an estimate, and say
  when the battery is at the target already, instead of a start time for a
  charge that is not needed.

## [0.8.0] - 2026-12-21

### Added

- Night charging: storm charge charges the battery in the tariff's night
  zone, once a night, starting late enough to reach its own target at its
  own current before the night ends (`storm_charge.night`, also in
  Settings; off by default, for inverters that charge by their own time
  slots) ([`docs/DEVICES.md`](docs/DEVICES.md#night-charging)).
- Charging before an outage: storm charge charges the battery before the
  next planned outage from any source, once an outage, late enough to
  reach its own target at its own current 15 minutes before it
  (`storm_charge.before_outage`, also in Settings; off by default). The
  Outages card says whether the battery lasts through the outage at the
  present load ([`docs/DEVICES.md`](docs/DEVICES.md#charging-before-an-outage)).
- Outages and weather warnings, from as many sources as listed: the
  planned outages of a Ukrainian queue from YASNO (Kyiv, Dnipro) or
  outage-data-ua (DTEK Kyiv, Kyiv region, Dnipro, Odesa, Poltava), any
  iCalendar of outages, and the weather warnings of Meteoalarm (Europe) or
  the US National Weather Service for the site. They show on the Live
  view, in `GET /api/v1/outages` and on the HelioDash System device, and
  night charging can charge to 100% before a planned outage (`outages`,
  `site`, `storm_charge.night.full_before_outage`, also in Settings, which
  offer only the sources that serve the station's country; a weather
  source without the station's coordinates waits for them and does not
  hold up saving)
  ([`docs/DEVICES.md`](docs/DEVICES.md#outages-and-weather-warnings)).
- Home Assistant controls of the night and before-outage plans on the
  charging device: a switch, the target SOC and the current of each, which
  an automation can set, such as from a solar forecast
  ([`docs/DEVICES.md`](docs/DEVICES.md#the-plans-in-home-assistant)).
- Tariff and grid cost: one price or a day and night zone on whole local
  hours (`tariff`, also in Settings). The History view shows the grid
  import by zone and its cost this month, today and per day,
  `GET /api/v1/tariff/cost` returns it, and the HelioDash System device
  publishes the zone now and the cost of today and of the month
  ([`docs/DEVICES.md`](docs/DEVICES.md#tariff-and-grid-cost)).
- Battery runtime: how long the system battery carries the load down to
  `system.battery_reserve_soc` (10% by default), from the draw of the last
  30 minutes, and while it charges, the time to full. The energy comes from
  the BMS capacities, or from the state of charge and
  `system.battery_capacity_ah`. Shown on the Energy flows card and published
  as Battery usable energy, Battery runtime and Battery time to full on the
  HelioDash System device, which carries these with one device too
  ([`docs/DEVICES.md`](docs/DEVICES.md#battery-runtime)).
- Ampere-hour counter for a battery without a BMS link, a third battery
  data mode (`system.battery_mode: counter`, with
  `system.battery_capacity_ah`): the system battery current is counted,
  held at full when the battery holds a set voltage at a low current for
  some minutes, as a battery monitor tells it, or else while an inverter
  is in the float stage, and saved across restarts; after a start, an
  unclean stop or a gap it is marked approximate until the next full charge. The system
  state of charge, the battery runtime, Home Assistant and storm charge use
  it. Profiles name the full-battery stage in a new `battery_full` block
  ([`docs/DEVICES.md`](docs/DEVICES.md#ampere-hour-counter)).
- Battery remaining capacity on the HelioDash System device.
- Automatic clock correction, off by default: with `clock_sync.auto` on,
  or Correct the clocks automatically in Settings, a device clock that
  drifts further than `clock_sync.max_drift` (30 seconds by default) is
  synced with the checks of the Sync Inverter Clock button, at most once an
  hour per device, and only while the kernel reports the host clock
  synchronised by NTP with a small error bound. Each sync is logged
  ([`docs/DEVICES.md`](docs/DEVICES.md#storm-charge-and-the-clock)).

### Changed

- Settings are split into groups, one shown at a time: General, Devices,
  Battery, Tariff and outages, MQTT and service; a link such as
  `#settings/battery` opens one. The configuration is still one form with
  one Save, and a problem in another group opens that group.
- The Ukrainian panel, README and site call storm charge «Заряд від мережі»
  (charge from the grid) instead of a literal «штормовий заряд». English
  texts, configuration keys and Home Assistant entities are unchanged.

## [0.7.1] - 2026-12-20

### Changed

- New HelioDash mark in the web panel, its favicon and the site: a gauge
  under the sun's rays instead of a pulse line in a sun.
- Releases are no longer published as `docker.io/gorbyo/solargo` and
  `ghcr.io/gorbyo/solargo`, the project's former name: 0.7.0 is the last
  image there. Use `gorbyo/heliodash`, see docs/DEPLOYMENT.md, "Upgrading
  from SolarGo".

## [0.7.0] - 2026-12-20

Every device is described by a YAML profile, SRNE inverters included, and
the Go driver is gone. Change the configuration by hand before upgrading:
see docs/PROFILES.md, "Upgrading from v0.6". Finish storm charge sessions
before upgrading.

### Changed

- Storm charge times out after 4 hours by default instead of 12. Without
  BMS communication it stops at a voltage the battery may take long to
  hold, and 12 hours kept the inverter charging from the grid too long. A
  timeout set in the config is kept.

- Devices no longer name a driver: every device is described by a profile,
  and `profile` alone selects it. A configuration that still has `driver` is
  refused with the profile that replaces it, so change it by hand:
  `driver: srne` with `profile: asp` becomes `profile: srne/asp` (likewise
  `srne/asp_sh3` and `srne/hesp_sh3`), and `driver: modbus` is dropped. See
  docs/PROFILES.md, "Upgrading from v0.6". SRNE entities keep their IDs and
  history; their Home Assistant device model becomes the profile's model,
  such as "ASP". A storm charge session the `srne` driver left running is
  restored through `srne/asp_sh3`.
- The web panel chooses the manufacturer and then the model of a device,
  instead of a driver and a profile. `GET /api/v1/drivers` is replaced by
  `GET /api/v1/profiles`, and the device status reports `profile` instead of
  `driver` and `inverterType`.
- Storm charge works on every SRNE profile, not only `srne/asp_sh3`: no SRNE
  model has one of its own, and the timed utility charging it is built on is
  the same on `srne/asp` and `srne/hesp_sh3`. On `srne/asp` the grid check
  reads the single phase. Verified on a single-phase ASP; not yet tried on
  `srne/hesp_sh3`.
- SRNE profiles refuse writes to the SOC settings while BMS communication
  is off, with a message, instead of timing out: the ASP firmware drops
  them without an answer then. Profiles describe such settings with the new
  `write_conditions`.
- Storm charge on SRNE leaves the charge cut-off SOC alone without BMS
  communication and stops at the target by itself, and sets the charger
  source priority from `PV Only` or `PV Priority` to `Hybrid` for the
  session, restoring it afterwards: otherwise the grid would only carry the
  load on a sunny day. On `srne/asp` it also turns timed discharging off for
  the session. `grid_charge` gains `target_soc_requires` and `settings`.
- The panel shows a write in progress on its control: the button reads
  "Writing…", the row is locked, and a line under it says that the write
  can take a few seconds, then that the inverter confirmed it, or why it
  failed.
- Storm charge on `srne/asp` no longer writes the time slots: it turns
  timed charging and discharging off, sets the output source priority to
  Solar, Utility, Battery and the charger source priority to Hybrid, and restores them in
  reverse, with a pause around the time slots. A session the previous
  recipe started is restored without its schedule, which is logged: finish
  storm charge sessions before upgrading. `grid_charge` settings gain
  `pause_ms` and are restored in reverse order.
- Without BMS communication, storm charge on SRNE stops once the battery
  has held the boost charge voltage for five minutes, instead of at the
  target SOC, which then follows the voltage and jumps with the charge.
  `grid_charge` gains `voltage_target`; the status reports `targetVoltage`,
  `voltageHoldSeconds` and `voltageHeldSeconds`, and the panel shows them.
- A write that gets no answer is read back and, when the device did not
  take it, sent once more, for one register and for a block. Gateways such
  as Solarman loggers drop a frame now and then, which made a storm charge
  start fail and roll back.
- The storm charge card in the panel shows progress from the SOC at the
  start to the target (the status gains `startSoc` and `remainingSeconds`),
  the time left in the panel's language, and the power as what reaches the
  battery: the grid supplies more, by the charger's losses. Its cancel
  button is no longer cut off on narrower screens.
- The Go driver of the SRNE inverters and the driver registry are removed:
  the SRNE profiles do everything the driver did, and its tests now run
  against them.
- `heliodash profile export <vendor/model>` writes a profile with its bases
  merged in, instead of the points of a driver.
- Modbus profiles are named `vendor/model`, after the vendor of the register
  map: `rfn_bms` is now `rfn/bms`, `seplos_bms_v3` `seplos/bms_v3`,
  `seplos_bms_v3_system` `seplos/bms_v3_system` and `eastron_sdm120`
  `eastron/sdm120`. A configuration with an old name is refused with the new
  one in the message. A profile of your own moves from `profiles/<name>.yaml`
  to `profiles/<vendor>/<model>.yaml`.

- `storm_charge.device` may name a device that cannot charge from the grid:
  it then offers no storm charge. Before, such a configuration was refused.

### Added

- Profile schema 2: a profile can extend another (`extends`), drop points of
  its base (`remove`), be only a base for others (`abstract`) and limit the
  registers of one read (`max_read_words`). Schema 1 files are read unchanged.
- The points of the SRNE inverters as profiles: `srne/asp`, `srne/asp_sh3` and
  `srne/hesp_sh3` on the base `srne/base`, checked by a test against the
  `srne` driver.
- Profiles can send writes before every write (`write_prepare`), such as the
  SRNE unlock, and keep settings in order (`write_rules`), such as the
  battery thresholds of SRNE inverters. The SRNE profiles carry both, checked
  against the `srne` driver by a test.
- Profiles can compute values (`compute`: `sum`, `product` with `lookup`, and
  `on_change`) and read and set the device clock (`clock`), with the drift
  sensor and the sync button.
- Profiles can describe storm charge (`grid_charge`): the target SOC and
  current points, the schedule that enables grid charging, the grid limits
  and the fault points. The SRNE profiles now hold every point and behaviour
  of the `srne` driver, storm charge on `srne/asp_sh3` included.

## [0.6.2] - 2026-12-19

### Fixed

- A device deleted in Home Assistant comes back: HelioDash subscribes to Home
  Assistant's status topic (`<discovery_prefix>/status`) and, when Home
  Assistant reports `online` after a restart or a reload of its MQTT
  integration, publishes discovery and every state again. Before, deleting a
  device cleared its retained discovery topics and only a restart of HelioDash
  brought it back.

## [0.6.1] - 2026-12-19

### Changed

- The web panel has the HelioDash mark of the project site, in its navigation
  and on the sign-in screen, and as the browser tab icon.

## [0.6.0] - 2026-12-19

The project is now called HelioDash: SolarGo is also the name of GoodWe's
inverter app. An installation upgrades by changing its image or binary only;
see [Upgrading from SolarGo](docs/DEPLOYMENT.md#upgrading-from-solargo).

### Changed

- The project, the command, the Go module, the repository and the images are
  called HelioDash, `heliodash`, `github.com/gorbyo/heliodash`,
  `gorbyo/heliodash` and `docker.io/gorbyo/heliodash`
  (`ghcr.io/gorbyo/heliodash`).
- Kept for installations that run today: the images
  `docker.io/gorbyo/solargo` and `ghcr.io/gorbyo/solargo` get the same
  releases; the image and the release archives have a `solargo` link to the
  command; the entrypoint reads `SOLARGO_CONFIG` and `SOLARGO_MQTT_BROKER`
  when the `HELIODASH_` names are unset; the compose stack keeps its project,
  service, data directory and `SOLARGO_*` variables; the default MQTT topic
  prefix stays `solargo`; the system device keeps the ID `solargo_system`,
  its unique IDs and its entity IDs such as `sensor.solargo_system_pv_power`;
  the panel keeps its settings in the browser.
- New configurations, from the container template and the example, set the
  MQTT client ID and topic prefix `heliodash`; the default client ID is
  `heliodash`.
- The panel's session cookie is renamed: everyone signed in signs in once
  more.
- The Quadlet units and the systemd unit are named `heliodash*`, with data in
  `~/.local/share/heliodash` and `/etc/heliodash` for new installations.

## [0.5.0] - 2026-12-19

Bluetooth on the host's own adapter, device state in the log, faster writes
behind a silent gateway and a stronger guard on Reset Machine.

### Added

- **Bluetooth on the host's own adapter**: a bus with `network_protocol: bluez_ble` and the adapter as its port, such as `hci0`, reads a BLE BMS through BlueZ over the system D-Bus, without an ESPHome proxy, so one small board can read inverters over USB and the network and a BMS over Bluetooth. It takes the same `ble_address` and characteristic settings as `esphome_ble`, and the panel offers it as "Bluetooth adapter of this host". An answer is taken only when its slave, function, length and CRC match the request, since a Seplos BMS V3 sends every answer to each client connected to it. In a container it needs only `-v /run/dbus:/run/dbus:ro`. Verified on an Orange Pi Zero 2W with a Seplos BMS V3 group ([`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-on-the-hosts-own-adapter), [`docs/DOCKER.md`](docs/DOCKER.md#bluetooth)).

- The log says when a device stops answering, answers only in part, or answers again, with its bus, port and slave ID, the first error and how long it was down: for example `device srne_main slave 1 on bus main (/dev/ttyUSB0), fast points: not answering: 0x0100/18: connect serial /dev/ttyUSB0: no such file or directory`. A first start with a missing adapter or a wrong address now shows the cause in `docker logs`, not only in the panel. Each change is logged once, not every poll cycle, and the fast and slow points are followed separately.

### Changed

- **Reset Machine**, and any profile button with `button_class: restart`, now asks for the device's ID to be typed in the web panel instead of a yes/no confirmation: the button stays disabled until the ID matches, so neither a stray click nor the wrong device in the picker resets an inverter.

### Fixed

- A BMS read through an ESPHome proxy could take another client's answer for its own: a Seplos BMS V3 sends every answer to each client connected to it, such as Home Assistant or a second SolarGo, and the read then failed. An answer is now taken only when its slave, function, length and CRC match the request, as on `bluez_ble`; an answer of the same length to another client's read of the same slave still cannot be told apart.
- A write to an SRNE inverter behind a gateway that never returns the answer to the unlock sent before every write took 3 s longer than needed: the unlock waited the whole bus timeout. It now waits at most 500 ms over Modbus TCP, RTU over TCP, Solarman V5 and Bluetooth; the write that follows reports the real outcome, as before. A direct serial port keeps the bus timeout, which is fixed when the port opens.

## [0.4.2] - 2026-12-18

The inverter clock from Home Assistant, the ASP's time-slot sensors and Reset
Machine kept out of Home Assistant.

### Added

- A **Sync Inverter Clock** button and an **Inverter Clock Drift** sensor in Home Assistant for each device with a clock (SRNE inverters): the button sets the inverter clock to SolarGo's local time, and the sensor shows how many seconds the clock runs ahead or behind, so an automation can keep the clock right. The button writes at the start of a second with the bus to itself, and refuses while SolarGo's time zone is UTC only because `TZ` is not set, or when the clock is more than 15 minutes off, which points to a different time zone; either would shift the inverter's schedule. In the Docker stack `TZ` is now empty by default instead of `UTC` ([`docs/DEVICES.md`](docs/DEVICES.md#storm-charge-and-the-clock)).

### Changed

- **Reset Machine** is no longer a Home Assistant button: on a dashboard it was too easy to press by accident and restarts the inverter controller. It stays in the web panel's Controls view, which asks for confirmation, and SolarGo takes no MQTT command for it, so a button left from an earlier version does nothing; SolarGo removes it from Home Assistant. A profile point can do the same with `panel_only: true` ([`docs/PROFILES.md`](docs/PROFILES.md)).

### Fixed

- Home Assistant got no sensors for the ASP's time-slot charging and discharging (the twelve slot times and the two enable flags): their discovery carried the entity category `config`, which Home Assistant accepts on controls but not on sensors, so it dropped them and logged an error for each. Sensors now carry only `diagnostic`; the controls keep `config`.

## [0.4.1] - 2026-12-18

The container image on Docker Hub and GHCR.

### Added

- A container image for `linux/amd64` and `linux/arm64`, published at each release as `docker.io/gorbyo/solargo` and `ghcr.io/gorbyo/solargo` with the tags `latest`, the minor version (`0.4`) and the exact version (`0.4.0`). The Docker Compose stack and the Podman Quadlet units now run it instead of building from the checkout, and Quadlet updates it with `podman auto-update`; `docker-compose.build.yml` and `Image=solargo.build` still build from source. The documentation starts with a single `docker run` ([`docs/DOCKER.md`](docs/DOCKER.md#a-single-container)). A lone container starts without MQTT: the first configuration names the broker only when `SOLARGO_MQTT_BROKER` is set, as the compose stack and the Quadlet units do, instead of looking up a `mosquitto` host that the network's DNS may resolve elsewhere.

## [0.4.0] - 2026-12-18

Solarman WiFi data loggers, running without MQTT, a SolarGo System device in
Home Assistant and configuration backups.

### Added

- Device order and the storm charge device in Settings: ↑ and ↓ move a device, which sets the order of its tabs, and `storm_charge.device` names the device storm charge runs on, so reordering cannot move it; empty keeps the automatic choice. `/api/v1/status` reports for each device whether it can charge from the grid (`gridCharge`) ([`docs/DEVICES.md`](docs/DEVICES.md#storm-charge-and-the-clock)).
- The HA config view has tabs like Live data: System, with two devices or more, generates a dashboard of the SolarGo System device (live power and state of charge, today's energy, energy totals, with only the metrics that have values), and each device keeps its own. A device's dashboard is now titled by the device and gets a path of its own, so several can sit in one Home Assistant dashboard. The YAML follows the panel's language, headings and card titles included, and gives every tile and graph line a short name without the device name, which Home Assistant otherwise puts in front and cuts off.
- Configuration backups: each save from the web panel that changes something first copies `config.yaml` to `backups/config-<UTC time>.yaml` next to it (mode 0600, the newest 20 kept), and the log lists the changed settings by bus and device ID, without secrets ([`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md#files)).
- A **SolarGo System** device in Home Assistant, with two devices or more: the combined PV, grid, load and battery power, the battery state of charge, today's energy and the energy totals of the system view, following the `system` settings and the battery mode as the panel does. States go to `<mqtt.topic_prefix>/system/state/<metric>`; the device ID `solargo_system` and that topic prefix are reserved, so a device with the ID `system` must be renamed ([`docs/DEVICES.md`](docs/DEVICES.md#the-solargo-system-device)).
- SolarGo runs without MQTT: leave `mqtt.broker` empty, in the YAML file or now also in the panel's Settings, whose broker field was required. The panel header shows MQTT as off, in grey, instead of counting it as a problem; the README and [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md) say so.
- Solarman WiFi data loggers (LSW-3 and similar): bus `network_protocol: solarman_v5` with a `tcp://<logger>:8899` port and the logger's `logger_serial`. Modbus RTU frames go wrapped in the Solarman V5 protocol, so profiles work unchanged; the web panel's bus settings and `modbus-probe` (`-logger-serial`) take it. Verified with an SRNE ASP inverter ([`docs/DEVICES.md`](docs/DEVICES.md#solarman-wifi-data-loggers)).

### Fixed

- SRNE inverters report `battery_power`, the battery voltage times the battery current, positive while discharging. No SRNE profile asked for it, so a device's History tab left Battery power empty, Home Assistant had no such sensor, and in the standard battery mode the system view had no battery power. History starts from the update; Home Assistant gets a new Battery Power sensor per inverter.

## [0.3.0] - 2026-12-17

The first release of SolarGo as a project of its own.

### Added

- The web panel speaks Ukrainian as well as English: the interface, point names, sections, text values and BMS flags. It follows the browser's language, has a switch in its header and keeps the choice in the browser; dates follow the chosen language. MQTT and Home Assistant keep the English names.
- Ukrainian README ([`README.uk.md`](README.uk.md)) and fresh screenshots of the current panel, in English and Ukrainian.
- History in SQLite ([`docs/HISTORY.md`](docs/HISTORY.md)): minute averages of the canonical metrics of every device and of the system view, kept 30 days, and hourly averages, minimums and maximums, kept for good, in `history.db` next to the configuration (`history` section). The web panel's History tab charts power, battery power and state of charge over 24 hours, 7 or 30 days, and the energy of each day; `GET /api/v1/history` and `GET /api/v1/history/energy` serve the data. The panel opens the tab named in the address, such as `/#history`.
- Several devices per instance ([`docs/DEVICES.md`](docs/DEVICES.md)): the configuration lists `buses` (serial ports or gateways) and `devices`, each with its own slave ID, driver, profile and MQTT topic prefix. Devices on one bus share its connection. Each device is its own Home Assistant device, and the web panel's Settings view edits buses and devices.
- Battery management systems as devices: built-in `rfn_bms` (GSL Energy packs) and `seplos_bms_v3` (Seplos POLO L) profiles, both not yet verified on hardware, new BMS metrics (`battery_soh`, capacities, cycles, cell voltage extremes, current limits) and a Battery Groups panel on the dashboard.
- Battery mode of the system view (`system.battery_mode`): `standard` takes the battery from the inverters, `custom` from the battery devices, for inverters that work by voltage without a BMS link. The custom mode weights the state of charge by capacity, and storm charge uses it.
- Bluetooth devices through an ESPHome Bluetooth proxy: bus `network_protocol: esphome_ble` with an `esphome://host:6053` port, the proxy's `api_key` (encrypted ESPHome native API) and the device's `ble_address`. Modbus RTU frames go over BLE, so profiles work unchanged; slave ID 0 is allowed on these buses. New `seplos_bms_v3_system` profile for the combined data of a Seplos parallel group, verified on two POLO L packs. `modbus-probe` takes `-ble-address` and `-input`. The proxy serves Bluetooth to one API client at a time, so it cannot be shared with Home Assistant ([`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-through-an-esphome-proxy)).
- `asp` profile: the charge voltages are writable (boost and float 48-58.4 V, recharge 44-54 V, 0.4 V steps), kept in the order recharge < float <= boost < overvoltage protection, and so are the discharge settings (under-voltage recovery and alarm, over-discharge voltage and delay, discharge limit voltage), kept in the order limit < over-discharge < alarm < recovery; the maximum discharge current is shown read-only ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md#writable-battery-voltages)).
- `asp` profile: time-slot charging and discharging are writable, the slots as `HH:MM` and both functions as Disabled/Enabled; the web panel shows a time field and confirms enabling, Home Assistant gets text entities. Writes to the charging slots wait while storm charge runs, since it restores them ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md#time-slot-charging-and-discharging)).
- `asp` profile: both MPPT inputs are read, `pv1_*` and `pv2_*` (`0x0107`-`0x0109`, `0x010F`-`0x0111`), and `pv_power` is their sum; before, PV1 alone counted as the PV input, so a second string was lost. `pv_voltage` and `pv_current` are gone; delete their Home Assistant entities by hand ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md#pv-inputs)).
- `packed_time` points can be writable.
- Points carry a `section` (such as Battery, Grid or Source Switching), and the web panel groups telemetry and writable settings under section headings; YAML profiles take a point `section`.
- The `asp` profile reads 49 more points checked on two live ASP units: firmware and protocol versions, fault codes 3-4, grid and PV battery charge currents, DC bus voltage, load ratio, the remaining battery voltage settings (`switch_to_utility_voltage` and `switch_to_inverter_voltage` writable), output settings, timed charge and discharge slots, and the inverter's battery kWh counters, which replace the amp-hour estimates. Its reads span short gaps within blocks the units answer, cutting the slow cycle from 40-odd reads to nine ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md)).
- SRNE reads never exceed the protocol's 32 registers; drivers can set a smaller read limit.
- Profiles take a device `kind` (inverter, battery, meter or other) and a point `offset`, applied after `scale`.
- System view: the dashboard combines the grid, PV, battery and load metrics of all devices (powers, currents and energies summed; levels averaged), optionally limited per part with the `system` section. `/api/v1/status` returns it in `system` and lists the devices in `devices`; status, register writes and the clock take `?device=<id>`.

- `asp` SRNE profile for ASF and ASP single-phase off-grid inverters: AC points from the phase C registers these models use, their machine-state list, and battery voltage settings scaled for 48 V ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md)).
- Dedicated `spi_h3p` and `hesp_sh3` hardware profiles.
- Per-phase grid voltage and current telemetry for three-phase inverters.
- SPI H3P, HESP SH3, and Modbus reference documents with validated operating notes.
- Modbus stall watchdog coverage on the current polling implementation.
- Managed SPI H3P storm charging with target SOC, current and timeout controls, persistent rollback, web controls, and Home Assistant MQTT Discovery entities.
- Docker image and an all-in-one Docker Compose stack with Mosquitto and optional Home Assistant (`deploy/docker`, [`docs/DOCKER.md`](docs/DOCKER.md)).
- Hardware driver model: `internal/driver` defines the driver contract and registry, and the SRNE support moved into the `srne` driver. Select it with a device's `driver` setting; an empty value keeps using `srne`.
- `/api/v1/status` reports the device `driver` and its `features`.
- Canonical metrics (`internal/metrics`, [`docs/METRICS.md`](docs/METRICS.md)): vendor-neutral metric IDs with fixed units and a Home Assistant-compatible sign convention. Telemetry values carry their metric in a new `canonical` field; MQTT topics and Home Assistant entities are unchanged.
- Generic derived metrics computed from canonical inputs (phase and PV string sums, battery power, energy losses and efficiency). SRNE-specific derivations moved into the `srne` driver.
- `modbus` driver for devices described by YAML profiles ([`docs/PROFILES.md`](docs/PROFILES.md)), with a built-in Eastron SDM120 meter profile (not yet verified on hardware). Own profiles go in `profiles/` next to the configuration file.
- Input registers (function code 4) and the `float32`, `string` and `bitfield` value types. Read requests never exceed 125 registers.
- `solargo profile export` writes a driver's points as a profile; `solargo profile check` validates profiles and shows the resulting reads.
- `GET /api/v1/drivers` lists drivers and their profiles; the web panel's Settings view selects the driver and profile from it.
- Storm charge runs through the driver's `GridChargeController`. The SRNE timed-charge schedule, managed settings, grid and fault checks moved into the `srne` driver. The recovery file records the driver that started the session.

### Changed

- Web panel redesign: navigation with icons, a tab bar at the bottom on phones and one service status button in the header; the dashboard shows the energy flows with a battery charge ring, today's counters, one card per BMS and the energy totals with a single timestamp; Controls lists the settings as rows with their ranges, and Cancel and Apply show only on a changed row. The Refresh button is gone, as the panel refreshes itself.
- SolarGo is documented as a project of its own: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) describes how it is built and [`ROADMAP.md`](ROADMAP.md) what is planned, replacing the implementation plan inherited from `srne-inverter-to-mqtt`; [`NOTICE`](NOTICE) records the attribution to that project. The release checklist, contributing guide and pull request template cover the `dev` branch, the panel's translations and container deployments.
- CI runs on pushes to `dev` and checks the syntax of the web panel's scripts, and the workflows use actions that run on Node.js 24.
- The vendor manuals and protocol PDFs are no longer kept in this repository: they are the publishers' property and not covered by its license. [`docs/reference/README.md`](docs/reference/README.md) lists each document with its public source, where there is one, and its SHA-256; the files are in a private reference repository.
- The SPI H3P profile is now `asp_sh3`: the SPI-8K/10K/12K-H3P is the ASP SH3 three-phase inverter under another name, with the same datasheet and manual. Home Assistant entities keep their IDs. It shares the ASP code for the 48 V battery voltage settings, SUB output priority and both MPPT inputs; the single-phase additions wait for a check on a three-phase unit. The ASF, ASP and ASP SH3 notes are one document with a model table, [`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md).
- Web panel Live data: a System tab and a tab per device. The System tab shows only the whole installation (energy flows, today's energy, battery groups, energy totals) from the system metrics, without averaged levels such as the grid voltage; efficiency and losses are computed from the system totals instead of one inverter's. A device tab shows 2-3 charts of its last 24 hours by device kind and its telemetry; a battery whose BMS reports each cell's voltage also shows each cell's deviation from the average, with the spread. The header keeps the service states, with modbus covering every device (`5/5 connected`), and loses the device picker; RAW data, Controls and HA config get their own. The service tiles that repeated the header are gone.
- Builds need Go 1.27 (`go.mod`, the `golang:1.27-alpine` Docker build stage); the code uses its standard library idioms (`go fix`).
- The `device` and `serial` configuration sections are replaced by `buses` and `devices`, and a device's `inverter_type` is now `profile`.
- The watchdog restarts the process when any device's polling stalls.

- Removed the `single_phase` SRNE profile, which read the AC phase from phase A. `asp` is the default SRNE profile.
- Changing the driver or profile clears the telemetry of the previous one, ignores values from a poll still running with it, and removes its points from Home Assistant discovery.
- The web panel hides the inverter clock for drivers without the `clock` feature.
- The web panel's dashboard, energy view and Home Assistant dashboard generator read canonical metrics. On single-phase SRNE profiles the generated dashboard now also lists PV voltage and current.
- Storm charge restore no longer writes zero when a captured setting is missing from the recovery file; it reports the missing value and keeps the session in restoring.
- `previousSettings` in the storm charge status now uses the driver's keys, such as `mains_charge_current_a`.
- The web panel and MQTT discovery show storm charge from the driver's `storm_charge` feature instead of a hard-coded profile check.
- Renamed the project to SolarGo: Go module `github.com/gorbyo/solargo`, binary and `cmd/solargo`, systemd unit `solargo.service`, install paths `/opt/solargo` and `/etc/solargo`.
- Default MQTT client ID is now `solargo`.
- HESP grid-connected active power is represented as a signed percentage according to the protocol reference.

### Removed

- SolarGo no longer migrates from `srne-inverter-to-mqtt` or from its own earlier builds. A configuration in the single-device layout (`device` and `serial` sections) is not converted: SolarGo refuses to start and says how to rewrite it ([`docs/DEVICES.md`](docs/DEVICES.md#coming-from-srne-inverter-to-mqtt)). The old SRNE profile names (`single_phase`, `three_phase`, `spi_h3p`, `asf` and their variants) are not accepted; use `asp`, `asp_sh3` or `hesp_sh3`. A storm charge recovery file without the driver that started the session is not restored. Home Assistant entities that earlier versions published and this one does not (the HESP grid controls on `asp_sh3`, the single PV input and battery energy estimates on `asp`, sensors of write-only actions) are no longer removed automatically: delete them in Home Assistant.

### Fixed

- `asp` profile: grid power had the wrong sign; it read negative while importing. The grid import energy now adds the battery charged from the grid (`today_grid_import_energy`, `total_grid_import_energy`): the inverter's import counters cover only the load, which made the energy losses and efficiency meaningless; those counters are renamed "Load Energy from Grid". The `asp` output source priority also offers SUB, and its charge current limits allow 200 A (120 A from the utility).
- `asp_sh3` (formerly `spi_h3p`): the boost, float and recharge voltages read half their value; they were scaled for a 24 V battery instead of 48 V. Output source priority also offers SUB, which the ASP SH3 manual lists.
- Mobile layout: the navigation labels no longer overlap when they are long, as in Ukrainian; the navigation scrolls sideways instead.
- Mobile layout: the header's service status no longer covers the clock, the energy flow nodes no longer overlap, and the flow lines meet the nodes at every width.
- History charts: end labels of lines that end at the same value, such as PV and grid at night, no longer overlap at the foot of the chart.
- Settings: Save configuration did nothing when a field was invalid, such as a new bus with no port or an ID with capitals: the browser blocked the form without a word. Each invalid field is now outlined and named next to the button, and fields hidden for the bus protocol are not checked.
- System view: a PV input voltage is averaged over the inputs that read more than 0 V, so an unused input no longer halves it ([`docs/DEVICES.md`](docs/DEVICES.md#the-system-view)).
- Fast points outside a profile's critical list are read again, in the slow cycle. Since the polling-pressure change they were never read: grid voltage, current and frequency and inverter voltage and frequency on single-phase profiles, inverter voltage and frequency on three-phase ones.
- Negative values can be written to signed settings, such as HESP grid-connected active power; they failed with an out-of-range error and the readback check compared signed and unsigned values.
- SPI H3P no longer exposes HESP-only grid export controls.
- SPI operating notes distinguish normal `PV Only` charging from low-SOC recovery charging.
- SOC threshold writes enforce the firmware's validated five-percentage-point safety gaps before sending Modbus commands.
- Storm charge now fails and rolls back when utility-priority charging is rejected instead of treating load-only Hybrid operation as battery charging.
- SRNE: the charge termination current (`0xE01C`) can no longer be set below 2 A, which the inverter refuses; the panel showed 0-10 A.
- SRNE: the panel and Home Assistant step the PV, maximum and utility charge currents by 5 A, as the inverter menu does; writes still take 0.1 A.
- Home Assistant YAML: entity IDs follow the names Home Assistant gives MQTT entities, the device name and the entity name, instead of the point IDs; 24 of the `asp` profile's entities, such as the cut-off SOCs, and two storm charge controls pointed at entities that do not exist. The Configuration section shows the settings' controls instead of read-only sensors.

### Security

- The web panel asks for a password, set on the first visit and stored hashed (PBKDF2-SHA256) in `auth.json` next to the configuration. A login sets an `HttpOnly`, `SameSite=Strict` session cookie that lasts 30 days; every API endpoint but `/healthz` and `/api/v1/auth*` answers 401 without it. Five wrong passwords in a row lock an address out for a minute, doubling up to 15 minutes. The header has Log out, Settings changes the password and logs out every other browser, and `solargo password` resets a forgotten one.
- The web API rejects state-changing requests that a browser sends from another site (Go's `http.CrossOriginProtection`), so a page open in the same browser can no longer write inverter registers, start storm charge, set the clock or change the configuration through the panel. Requests without browser headers, such as `curl`, still pass.
- `GET /api/v1/config` no longer returns the MQTT password and the ESPHome API keys: a secret that is set comes as `********`, and a configuration saved with it keeps the stored value. An empty field clears the secret.

## [0.2.0] - 2026-07-19

### Added

- Transparent RTU-over-TCP and Modbus TCP gateway transports.
- Configurable single-phase and three-phase inverter profiles.
- Three-phase load and grid telemetry, dual-PV string telemetry, and aggregate power sensors.
- SPI-12K-H3P battery, charging, source, bypass, and grid export controls.
- Home Assistant controls and generated dashboard YAML for the new telemetry and settings.

### Changed

- Critical power and BMS charge-limit values are polled more frequently.
- Writable register updates are read back and verified after Modbus writes.
- Charge-current bounds now follow the selected inverter profile.

### Fixed

- Control form edits are preserved while live telemetry refreshes.
- Numeric controls display engineering values instead of raw scaled register values.
- Three-phase load and grid power are calculated from their phase registers.

## [0.1.0] - 2026-03-28

### Added

- Initial public release.
- Single-binary Go service for SRNE Modbus RTU polling over local serial.
- YAML configuration file management.
- Embedded web UI for runtime status, telemetry, safe writes, and service configuration.
- MQTT publishing with Home Assistant Discovery.
- Writable inverter settings exposed as MQTT `select` and `number` entities.
- Linux `amd64` and `arm64` release artifacts through GitHub Actions.
