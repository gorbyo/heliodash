# Security Policy

## Supported versions

Security fixes go into the latest release only. Before reporting, check that
the problem is still present in the latest release or on the `dev` branch.

| Version          | Supported |
| ---------------- | --------- |
| latest (0.3.x)   | yes       |
| older releases   | no        |

## Reporting a vulnerability

Do not open a public issue, pull request or discussion for a vulnerability.

Report it privately through GitHub:
[Report a vulnerability](https://github.com/gorbyo/heliodash/security/advisories/new)
(the **Security** tab of the repository, then **Report a vulnerability**).

Please include:

- the HelioDash version or commit, and how it is installed (archive, Docker,
  Podman),
- what an attacker can do and what they need for it (network access to the
  panel, access to the MQTT broker, a logged-in session, local access),
- steps to reproduce, or a proof of concept,
- the hardware involved, if the problem concerns writes to a device.

HelioDash is maintained by one person in their spare time. Expect an
acknowledgement within a week. The fix is worked out in the private advisory,
released as a new version, and then the advisory is published with credit to
the reporter, unless you prefer not to be named.

## Scope

Of particular interest:

- bypassing the web panel password, the session cookie or the CSRF checks,
- reading or changing the configuration, `auth.json` or history without
  logging in,
- register writes outside the allowed settings or their limits, through the
  panel, the API or MQTT,
- leaking secrets (MQTT password, panel password hash) through the API, logs
  or Home Assistant discovery.

Not treated as vulnerabilities, because they follow from how HelioDash is meant
to be deployed:

- the panel serving plain HTTP: on an untrusted network put it behind HTTPS
  (see [`docs/PANEL.md`](docs/PANEL.md#password)),
- anyone who can publish to the MQTT broker being able to change the settings
  that HelioDash exposes to Home Assistant: protect the broker with credentials
  and ACLs,
- access to the serial port, the Modbus gateway or the ESPHome proxy, which
  gives direct control of the device without HelioDash.
