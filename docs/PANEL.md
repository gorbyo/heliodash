# Web panel

English | [Українська](PANEL.uk.md)

The panel is built into the binary and listens on `http.listen`, by default
`http://127.0.0.1:8080`; in the container image, on port 8080 of every
address. In Home Assistant's sidebar it uses Home Assistant's login instead of
a password of its own, see [HOME_ASSISTANT.md](HOME_ASSISTANT.md#add-on).

Settings → General → Access to the panel chooses whether it opens on this
computer only or from the home network too, and its port. A port that another
program holds is refused. The change takes effect after a restart of HelioDash.
In a container and in the add-on the port is set outside HelioDash.

## Password

The panel asks for a password. The first visit sets it, so open the panel
right after the first start; until then HelioDash logs that it is waiting for
one. A login lasts 30 days in that browser, the header has a Log out button
and Settings → Security changes the password, which logs out every other browser. The
password is stored hashed (PBKDF2-SHA256) in `auth.json` next to the
configuration file. To reset a forgotten one, run `heliodash password -config
<config.yaml>`, type the new password and restart HelioDash; in the container,
`podman exec -it heliodash heliodash password -config /data/config.yaml`. The
panel serves plain HTTP: on an untrusted network put it behind HTTPS.

## Information and full mode

HelioDash has two modes, chosen in Settings → General or with `mode:` in the
configuration:

- **information**, which a new installation starts in: the dashboard, the
  device views, the history and the outages. HelioDash writes nothing to the
  devices: no controls in the panel, in Tools only the
  [register reader](#register-reader) and the diagnostics, no storm charge, no night or
  before-outage charge and no clock correction, and the service refuses such
  writes from the API and from MQTT too. Home Assistant gets the sensors of
  the main metrics only; the other entities are removed from it.
- **full**: everything. Turning it on asks to confirm that wrong settings
  can damage the battery or the inverter, or void its warranty. A
  configuration from before the modes, without `mode:`, is full, so an
  update takes nothing away.

## Guest access

Settings → Security can also set a guest password. A guest only looks: the
system as a whole, the history and the outages, without the device tabs
and battery groups, settings, controls, tools, the efficiency,
or the services' problems. The service gives a guest's login no addresses, MQTT topics or
error texts, and refuses it anything else. A new guest password, or turning it off, logs every guest out
and leaves the owner logged in.

## Testing a connection

Settings → Devices has Test the connection at every bus and device. It tries
the settings as they stand in the form, before you save them:

- at a bus, whether the port, the gateway or the Bluetooth device can be
  connected to;
- at a device, whether it answers at its slave ID and has the registers of
  the chosen model, with a few of the values read. Compare them with the
  device's own screen: a wrong model may answer too, with wrong values.

A test of a silent address may take half a minute. Stop the test, or any change
to the settings of that bus or device, ends it.

When it fails, the answer says what to check, with the exact error below.
The test writes nothing and works in the information mode too. The devices
that already use the same port or gateway wait until it ends.

## Register reader

Tools → Registers reads up to 64 registers of
the selected device at any address, for writing or checking a
[profile](PROFILES.md). It only reads, so the information mode has it too.

- The address is hexadecimal (`0xE009` or `E009`) or decimal (`57353`); digits
  alone are decimal, and the line under the field shows both. In the full
  mode an address in the table of Tools → RAW data fills it in.
- Every register is shown in hex and as a number, with the point of the
  profile that starts there. "Show as" reads them as signed numbers, as pairs
  in either word order, or as text.
- A second read marks the registers that changed and shows what they were: a
  way to find a value that you change on the device's own screen.
- Input registers (function 4) are under More.

An error says what went wrong, with the exact Modbus error in its tooltip.
Not answering a request for an unknown address does not mark the device as
offline.

## Own device profiles

Tools → Profiles, in the full mode, adds a
[profile](PROFILES.md) for a device HelioDash does not know, or changes how it
sees one it knows:

1. Load a YAML file, or choose a profile to start from and press Open.
2. Give it a name, manufacturer/model. A new name leaves the built-in profiles
   as they are. The name of a built-in one puts yours in its place, which
   needs a confirmation: updates of HelioDash then no longer reach that
   profile.
3. Press Check the profile. The report says which devices will use it at once
   and what HelioDash may write to the device, with the address and the limits
   of each setting. Settings that are new or changed come first. Compare them
   with the manufacturer's document: a wrong address or limit can damage the
   equipment.
4. Save and use. The devices with this profile go by it at once. For another
   device, choose it as the model and save the settings.

The version before the last change is kept: Previous version opens it
in the editor, checked, to be saved; Restore does the same for a removed
profile. Delete for good, a checkbox when removing and a button at a removed
profile, leaves nothing to restore. A change that
would leave a device without a working profile is refused. The files are in
`profiles/` next to the configuration, and the
[audit log](HISTORY.md) records every change.

## Backup and restore

Settings → General → Backup saves the installation in one file and brings it
back, here or on another machine. The file holds the settings, your own
profiles, the battery counter and the whole history. Making it does not stop
HelioDash.

Passwords, keys and tokens stay out unless you tick Add passwords and keys.
Even without them the file holds addresses, names and the location: keep it to
yourself. The panel's password is never in it.

To restore, choose the file. HelioDash checks it whole and shows what it holds
and which passwords to enter again; nothing changes until you confirm. Then it
restarts with the restored data:

- in **information mode**, whatever the mode was in the backup. If HelioDash
  still runs on the old machine, stop it there before you turn the full mode
  on: two of them would write to the same inverters;
- with this machine's panel password and address. The history goes next to the
  configuration, also when it was kept elsewhere;
- with a battery counter marked approximate until the next full charge.

The data from before are kept in `backups/before-restore-<UTC time>/` next to
the configuration, the last three times. To go back, stop HelioDash, move the
files from there over the present ones and start it again. A restore is
refused while a storm charge runs.

## Diagnostics file

Tools → Diagnostics makes a text file for a bug report or a new
device profile and shows it. Nothing is sent: read it through, then download
or copy it and attach it yourself. It holds:

- the version, how HelioDash runs, the mode and the polling intervals;
- the buses with their protocol, and the devices with their profile, state
  and last error;
- the latest value of every point read, with its address and raw registers,
  and the points that were not read;
- how each device's requests got through in the last 24 hours, by the hour:
  the share read at the first attempt, those that a repeat recovered or that
  were lost, why, and the time to an answer;
- the devices' faults and silences of the last 7 days;
- the last lines of the log about the devices, since the start;
- the text of your own profiles that a device uses.

It is put together from these fields only, not from the whole configuration.
Passwords, keys, IP, MAC and URL addresses, device names, the location, the
outage queue, chats, MQTT topics and serial numbers are left out; in errors,
log lines and your own profiles they are replaced with `<hidden>`. The IDs of
buses and devices stay, so look at them if you put a name there.

## On a phone

On a phone the panel can be put on the home screen: Share → Add to Home
Screen in Safari, or the menu's Install app / Add to Home screen in Chrome.
It then opens full screen with its own icon. Chrome installs it as an app
over HTTPS only (or on `localhost`); over plain HTTP it adds a shortcut that
opens in the browser.

## Languages

The web panel speaks English and Ukrainian. It follows the browser's language
and has a switch in its header; the choice is kept in the browser. Point names,
sections and text values from the drivers are translated in the panel only:
MQTT and Home Assistant keep the English names. To add a language, copy
[`web/dist/locales/uk.js`](../web/dist/locales/uk.js), whose keys are the English
text, translate its values and list the language in
[`web/dist/i18n.js`](../web/dist/i18n.js) and the page's scripts.

## Inverter clock

A device's tab in Controls can read and set its local wall clock. **Sync now**
sets it to HelioDash's own time, taken as it is written; it refuses a clock more
than 15 minutes off, which usually means another time zone. **Set time…** writes
the time in the form, which the browser's local date and time fill in. A
write is always explicit. A correct inverter clock is required for daily
counters and the built-in timed charging schedule.

[DEVICES.md](DEVICES.md#storm-charge-and-the-clock) tells how to keep it right
automatically.

## Screenshots

### Live data: the whole system

The energy flows, the battery groups, the outages and the energy.

![Live data, system view](screenshots/web-panel-live.png)

### Live data: one device

Charts of the last 24 hours and every point the driver reads, grouped by section.

![Live data, device view](screenshots/web-panel-device.png)

### Live data: a battery group

The batteries of the group side by side, with the difference between them.

![Live data, battery group](screenshots/web-panel-group.png)

### History

![History charts](screenshots/web-panel-history.png)

### Controls

The tabs are those of Live data and History. System has
storm charge, for the whole station. A device's tab has its clock and its writable settings.

![Controls, an inverter's tab](screenshots/web-panel-controls.png)

### Settings: grid charge

The night charge, the charge before an outage and the inverter that charges.

![Settings, grid charge](screenshots/web-panel-grid-charge.png)

### Mobile layout

<img src="screenshots/web-panel-mobile.png" alt="Mobile web panel" width="390">
