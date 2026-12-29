# User documentation

The sources of the documentation at heliodash.org/docs: one folder for each
language, now Ukrainian (`uk/`). The technical reference in English stays in
[`docs/`](../docs).

[Zensical](https://zensical.org) (MIT) builds it. To see it while writing:

```bash
podman build -t heliodash-manual manual
podman run --rm -it -p 8000:8000 -v "$PWD:/src:z" heliodash-manual
```

Then open <http://localhost:8000/docs/uk/>. A page that names a button or a message of
the panel uses the panel's own words, from `web/dist/locales/uk.js`.

The `pages` workflow publishes it with the website on a push to `main`. It
describes the released version: a change of the panel goes in together with its
release.

## Licenses

Zensical and its theme are MIT, the theme's icons in use ISC and Apache-2.0.
Two parts are outside the list in [`CLAUDE.md`](../CLAUDE.md) and were
approved by the copyright holder for this site only, on 2026-12-27; neither
goes into HelioDash itself:

- `pathspec` (MPL-2.0), used while building;
- `focus-visible` (W3C), inside the theme's script, served with the pages.
