# Contributing

## Scope

HelioDash is a local, Linux-hosted service for monitoring and controlling solar
inverters, batteries and meters, with Home Assistant integration over MQTT.
SRNE inverters have a driver of their own; other Modbus devices are described
by YAML profiles. [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) shows how the
parts fit, and [`ROADMAP.md`](ROADMAP.md) what is planned.

Good contributions include:

- profiles for more devices (see [`docs/PROFILES.md`](docs/PROFILES.md)),
- verified register coverage for existing profiles,
- safer write handling,
- MQTT and Home Assistant interoperability improvements,
- Linux, Docker and Podman deployment improvements,
- web panel, translation and documentation improvements backed by real-world
  usage.

For anything larger than a fix, open an issue first to agree on the approach.
Report vulnerabilities privately as described in [`SECURITY.md`](SECURITY.md),
not in a public issue. Everyone taking part is expected to follow the
[Code of Conduct](CODE_OF_CONDUCT.md).

## Development workflow

1. Fork the repository and branch from `dev`. Pull requests go to `dev`;
   `main` only receives releases.
2. Keep changes small and explain the user-facing reason in the PR.
3. Run the checks before opening a PR; CI runs the same:

   ```bash
   gofmt -l .          # prints nothing
   go vet ./...
   go test ./...
   for f in web/dist/*.js web/dist/locales/*.js; do node --check "$f"; done
   ```

   Without a local Go or Node.js, run them in containers:

   ```bash
   podman run --rm -v "$PWD:/src:z" -w /src docker.io/library/golang:1.27-alpine \
     sh -c 'gofmt -l .; go vet ./... && go test ./...'
   podman run --rm -v "$PWD:/src:z" -w /src docker.io/library/node:24-alpine \
     sh -c 'for f in web/dist/*.js web/dist/locales/*.js; do node --check "$f" || exit 1; done'
   ```

4. If you touch the web panel, check it in English and Ukrainian and on a
   phone-sized screen, and attach screenshots when the visual change matters.
5. If you change register mappings or writable settings, note the exact
   hardware model, firmware and how the change was validated.
6. Add user-visible changes to the `[Unreleased]` section of
   [`CHANGELOG.md`](CHANGELOG.md).

## Expectations

- Code, comments, commit messages and documentation are in English. The
  READMEs also have a Ukrainian translation, [`README.uk.md`](README.uk.md):
  keep the two in step.
- New text in the web panel is written in English and added to
  [`web/dist/locales/uk.js`](web/dist/locales/uk.js) with its Ukrainian
  translation.
- Prefer stable Linux serial paths such as `/dev/serial/by-id/...`.
- Do not submit speculative register writes without validation notes.
- Avoid large refactors mixed with protocol changes.
- Do not add vendor manuals or protocol PDFs to the repository; list them in
  [`docs/reference/README.md`](docs/reference/README.md) instead.

## Licensing and Contributor License Agreement (CLA)

HelioDash is licensed under **GNU AGPL v3.0 only** ([`LICENSE`](LICENSE)).

Every contribution (pull request, patch, profile, translation, or
documentation change) submitted to this repository is accepted under the
following Contributor License Agreement. It lets the copyright holder change
the license of HelioDash later, or offer it under other terms besides the
AGPL, without asking every contributor again. What was released under the AGPL
stays available under it.

1. **You keep your copyright.** You retain ownership of your contribution.
2. **Permission to submit.** You confirm that your contribution is your own
   original work (or that you have the legal right to submit it under these
   terms) and that, if you submit it on behalf of an employer or organization,
   you are authorized to do so.
3. **License grant to the project.** You grant **Oleh Horbachov (gorbyo)**
   and successors a perpetual, worldwide, non-exclusive, no-charge,
   royalty-free, irrevocable copyright and patent license to reproduce,
   prepare derivative works of, publicly display, publicly perform,
   distribute, and **sublicense** your contribution under `AGPL-3.0-only` as
   well as under other license terms, commercial ones included, for HelioDash.
4. **No warranty.** Your contribution is provided "as is", without warranties
   or conditions of any kind.

By opening a pull request or submitting a contribution to HelioDash, you agree
to these terms. If you cannot agree to them, please do not submit the
contribution.
