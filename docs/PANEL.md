# Web panel

English | [Українська](PANEL.uk.md)

The panel is built into the binary and listens on `http.listen`, by default
`http://127.0.0.1:8080`; in the container image, on port 8080 of every
address. In Home Assistant's sidebar it uses Home Assistant's login instead of
a password of its own, see [HOME_ASSISTANT.md](HOME_ASSISTANT.md#add-on).

## Password

The panel asks for a password. The first visit sets it, so open the panel
right after the first start; until then HelioDash logs that it is waiting for
one. A login lasts 30 days in that browser, the header has a Log out button
and Settings changes the password, which logs out every other browser. The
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
  devices: no controls or RAW data in the panel, no storm charge, no night or
  before-outage charge and no clock correction, and the service refuses such
  writes from the API and from MQTT too. Home Assistant gets the sensors of
  the main metrics only; the other entities are removed from it.
- **full**: everything. Turning it on asks to confirm that wrong settings
  can damage the battery or the inverter, or void its warranty. A
  configuration from before the modes, without `mode:`, is full, so an
  update takes nothing away.

## Guest access

Settings → General can also set a guest password. A guest only looks: the
system as a whole, the history and the outages, without the device tabs
and battery groups, settings, controls, RAW data, the efficiency and
losses, or the services' problems. The service gives a guest's login no addresses, MQTT topics or
error texts, and refuses it anything else. A new guest password, or turning it off, logs every guest out
and leaves the owner logged in.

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

The Controls view can read and set the inverter's local wall clock. The panel
uses the browser's local date and time rather than the server timezone, and a
write is always explicit. A correct inverter clock is required for daily
counters and the built-in timed charging schedule.

[DEVICES.md](DEVICES.md#storm-charge-and-the-clock) tells how to keep it right
automatically.

## Screenshots

### Live data: the whole system

Power flow, today's energy, the battery groups and the system totals.

![Live data, system view](screenshots/web-panel-live.png)

### Live data: one device

Charts of the last 24 hours and every point the driver reads, grouped by section.

![Live data, device view](screenshots/web-panel-device.png)

### History

![History charts](screenshots/web-panel-history.png)

### Controls

The inverter clock and the writable settings.

![Controls](screenshots/web-panel-controls.png)

### Mobile layout

<img src="screenshots/web-panel-mobile.png" alt="Mobile web panel" width="390">
