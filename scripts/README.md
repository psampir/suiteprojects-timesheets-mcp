# Screenshots

Product screenshots for the README, generated without any real account data:

```sh
# from the repository root:
make build
cd scripts
npm install
node screenshots-fixture.mjs   # offline mock grid (default path)
```

`screenshots-fixture.mjs` drives the real extension against a polished
fixture page at a fake tenant hostname and writes `docs/images/grid-before.png`,
`grid-filled.png`, and `grid-dialog.png` (demo data: Acme/Globex, current
week). Popup captures (`popup-light.png`, `popup-dark.png`) come from
`screenshots.mjs`, which instead opens your real tenant in an isolated
profile (`SUITEPROJECTS_BASE_URL=…`, you sign in yourself) and replaces
visible company/user/project/phase names with generic values before
capturing — use it only if you want pixel-real surroundings.

# Extension smoke test

Offline end-to-end check of the real extension against the real Go bridge
daemon and a fixture timesheet grid (served at a tenant hostname via route
interception in an isolated browser profile — no account or network):

```sh
# from the repository root:
make build
cd scripts
npm install
node extension-smoke.mjs
```

Override the browser executable with `SUITEPROJECTS_BROWSER=/path/to/browser` (see `browser.mjs` resolution order).
It verifies popup connection, `read`, `projects`, `phases`, and a full
`fill` cycle (row clearing via the delete flow, cell + JIRA ID/notes dialog,
unsaved banner, read-back verification).

# History logic unit tests

Offline Node tests for the week containment/overlap predicates and the
list paging collector in `../internal/extension/historyrows.js` (loaded by
the service worker via `importScripts`):

```sh
node history-unit.mjs
```

# Extension icons

After changing `../assets/logo.svg`, regenerate the extension icons
(16/32/48/128 px) into `../internal/extension/icons/`:

```sh
cd scripts
npm install
node render-icons.mjs
```

# Lab scripts (development only)

Playwright helpers used to inspect the SuiteProjects Pro grid while
maintaining the extension selectors in `../internal/extension/content.js`. They are
not part of the shipped binary.

```sh
cd scripts
npm install
SUITEPROJECTS_BASE_URL=https://your-tenant.app.netsuitesuiteprojectspro.com \
  node lab-inspect.mjs
```

`SUITEPROJECTS_BASE_URL` is required. The browser executable is resolved by
`browser.mjs` (`SUITEPROJECTS_BROWSER`/`SUITEPROJECTS_EDGE` env, PATH lookup,
then standard per-OS install locations). The scripts use
a separate Playwright profile under `~/.suiteprojects-mcp/edge-profile` and
never touch your normal browser profile.
