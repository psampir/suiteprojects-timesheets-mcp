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

Override the browser executable with `SUITEPROJECTS_EDGE=/path/to/browser`.
It verifies popup connection, `read`, `projects`, `phases`, and a full
`fill` cycle (row clearing via the delete flow, cell + JIRA ID/notes dialog,
unsaved banner, read-back verification).

# Lab scripts (development only)

Playwright helpers used to inspect the SuiteProjects Pro grid while
maintaining the extension selectors in `../internal/extension/content.js`. They are
not part of the shipped binary.

```sh
cd scripts
npm install
SUITEPROJECTS_BASE_URL=https://your-tenant.app.netsuitesuiteprojectspro.com \
  npx tsx lab-inspect.ts
```

`SUITEPROJECTS_BASE_URL` is required. `SUITEPROJECTS_EDGE` overrides the
browser executable path (default: Microsoft Edge on macOS). The scripts use
a separate Playwright profile under `~/.suiteprojects-mcp/edge-profile` and
never touch your normal browser profile.
