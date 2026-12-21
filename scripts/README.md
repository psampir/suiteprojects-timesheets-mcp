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
