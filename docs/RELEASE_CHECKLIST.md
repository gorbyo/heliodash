# Release checklist

Work lands on `dev`; a release merges it into `main` and tags it. Versions
follow [semantic versioning](https://semver.org/); before 1.0 a minor
version may change the configuration or the API, and the changelog says how
to migrate.

## Before tagging

1. CI is green on the last `dev` commit.
2. Run the checks locally:

   ```bash
   gofmt -l .          # prints nothing
   go vet ./...
   go test ./...
   for f in web/dist/*.js web/dist/locales/*.js; do node --check "$f"; done
   ```

   When a dependency or the Go version changed, also run
   `sh scripts/third-party-licenses.sh > LICENSES/THIRD_PARTY.txt`.

3. In [`CHANGELOG.md`](../CHANGELOG.md), rename `[Unreleased]` to the version
   and date, `## [0.3.0] - YYYY-MM-DD`, and open a new empty `[Unreleased]`.
4. Update [`ROADMAP.md`](../ROADMAP.md).
5. Smoke-test a container built from the release commit (see
   [DOCKER.md](DOCKER.md)) against real devices:
   - the panel asks for the password and logs in; Log out works;
   - Live data, History, Controls and Tools → RAW data show current values for
     every device and the system view;
   - one writable setting is written from the panel and read back;
   - Home Assistant shows the devices through MQTT discovery, and one
     setting written from Home Assistant reaches the device;
   - the panel looks right in English and Ukrainian, on a desktop and on a
     phone.
6. If the panel changed, refresh the screenshots in
   [`docs/screenshots`](screenshots), in both languages.

## Tagging

```bash
git checkout main
git merge --ff-only dev        # or a merge commit if main has moved
git tag -a v0.3.0 -m "HelioDash v0.3.0"
git push origin main v0.3.0
git checkout dev
```

The tag starts the release workflow, which tests, builds Linux `amd64` and
`arm64` archives and the Windows installer and publishes them with
`checksums.txt` as a GitHub release.

### A pre-release

A tag with a hyphen, such as `v0.20.0-beta.3`, is published as a pre-release and
does not become the latest release; its image gets only its own tag, not
`latest`. Tag the tested commit of `next`, leave `main` alone and do not bump
the add-on. Its notes are `.github/releases/<tag>.md`, which the workflow takes
where it is there, else GitHub lists the commits. In them say what to try, which profiles only read, to
download a backup first, and what stands in the way back to the last release.

Once the tag is pushed, set `BETA` and `BETA_GUIDE` in `.github/workflows/pages.yml` on
`main` to it: that publishes its user guide at heliodash.org/docs/beta/uk/. With the final release
empty `BETA` again, and the address leads to the guide of the release.

## After the release job

- The release has both archives, the Windows installer and `checksums.txt`.
- The installer runs on a Windows computer, over an installation of the version
  before too.
- One archive runs on a Linux host: `heliodash --config ...` starts and
  `curl http://127.0.0.1:8080/healthz` answers.
- Edit the generated release notes: put the changelog section of the
  version at the top.
- Once the image workflow has published the tag, bump `version` in
  `heliodash/config.yaml` of
  [heliodash-ha-addon](https://github.com/gorbyo/heliodash-ha-addon) to the
  release's version and push it (docs/HOME_ASSISTANT.md).
