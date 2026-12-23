# Troubleshooting

## Bridge: not connected

The daemon sends a WebSocket heartbeat every 15 s and the extension answers
`pong`, plus a 30 s `chrome.alarms` keepalive, so the service worker stays
connected even when the popup is closed. `timesheet_bridge_status` shows the
last disconnect time and close code (for example `code 1001` means Edge
suspended the service worker; reload the extension in `edge://extensions`).

Open the SuiteProjects Pro timesheet, click the extension icon, and press
**Reconnect** (or **Save & Connect**). Then call `timesheet_bridge_status`
again.

Note: the daemon is on-demand: it starts at the first bridge tool call
(`timesheet_bridge_status` and `doctor` start it too) and exits after an idle
timeout (default 10 minutes). A daemon that idled out simply restarts on the
next call (the extension reconnects within a few seconds).

If the open tab is the **timesheets list** rather than a weekly grid,
`timesheet_status` (and the CLI) answer with the open weeks parsed from the
list (id, period, hours), then open one of those weeks to fill or preview a
diff against it. History commands work from the list tab directly.

If it still fails:

- The tab URL must match a host allowed by the extension (standard `*.netsuitesuiteprojectspro.com`, or the site origin granted in the popup (see the popup's allowed-sites line)).
- The popup must show the same port and token as `timesheet_bridge_status`.
- Reload the extension in `edge://extensions` after changing its files.
- Check the daemon: `lsof -nP -iTCP:37421 -sTCP:LISTEN` and
  `lsof -nP -iTCP:37422 -sTCP:LISTEN`.

## Port 37421 is already in use

The first process owns the bridge; later sessions should become followers. A
stale process can keep the port after a crash.

```sh
lsof -nP -iTCP:37421 -sTCP:LISTEN
lsof -nP -iTCP:37422 -sTCP:LISTEN
```

Stop the stale PID, then restart the MCP. If a second daemon is fighting the
first, make sure only one `dist/bridge/daemon.js` is running.

## Requests time out

The content script must be alive in the tab. Keep the timesheet tab active while
the MCP reads or fills. A background tab can be suspended by Edge.

Enable debug logging:

```sh
SUITEPROJECTS_DEBUG=1 suiteprojects-timesheets bridge --wait
```

Logs are in `~/.suiteprojects-mcp/logs/`. The log may contain labels and project
names; do not paste it into a public issue.

## The open timesheet is … but the requested week starts …

The tool only fills the week that is open. Navigate to the requested week in
Edge, or pass a `week` that matches the open tab. The site week is
Saturday–Friday.

## Only Open timesheets can be filled

Submitted and approved timesheets are read-only. Open the current week or ask
for a correction through the normal process.

## Unmapped label

The entry label has no mapping. List the mappings:

```sh
suiteprojects-timesheets mappings
```

Add one with the exact project and phase:

```sh
suiteprojects-timesheets map \
  --label "ACME-1904" \
  --project "Acme : Acme - Platform 2026" \
  --phase "Platform Engineer" \
  --jira-id "ACME-1904"
```

Use `timesheet_projects` (or `suiteprojects-timesheets projects`) to see the exact option
text. That tool lists the project dropdown's preloaded options by default; pass a
`query` (or `--query` on the CLI) to search the full catalog through the project
picker's magnifier search popup, which includes projects outside the preloaded
list. Use `timesheet_phases` (or
`suiteprojects-timesheets phases --project "Acme : Acme - Platform 2026"`) for the phase
names. The `Client : Project` separator and the phase spelling must match the
site. The extension falls back to the same picker search automatically during
`fill` and `phases`, so search-only projects do not need manual selection.

## Missing hours

An entry has no (valid) hours. Supply a positive number, or pass
`includeIncomplete`/`--include-incomplete` if you really want the preview to
include it. A normal fill refuses `missing-hours` entries.

## Conflicts

An existing cell already has different hours. `timesheet_preview` shows the
conflict. Use `overwrite: true` (MCP) or `--overwrite` (CLI) only when you mean
to replace the existing value; otherwise clear the cell in the browser first.

## Empty rows stay behind

Reload the extension so row cleanup is active. After the
trash button, SuiteProjects Pro may show a native confirmation popover; the
extension handles it, but if you see it, click **OK**.

## A month-boundary week is split

SuiteProjects Pro can split a Saturday–Friday week into two timesheets. Open one
side, fill it, submit it, then open the other side and repeat. The tool reports
the period mismatch rather than guessing which part to use.

## Entries source not found

A file is optional: entries can be passed directly to the tools. If you
configured a JSON entries file and the server cannot find it, run
`suiteprojects-timesheets setup` to set the path, or point
`TIMESHEET_SOURCE_PATH` at your file:

```sh
export TIMESHEET_SOURCE_PATH="$HOME/path/to/entries.json"
```

The MCP inherits the environment from the client that starts it; put the
variable in the server entry of your client config. Running
`suiteprojects-timesheets doctor` reports exactly what is configured.

## Checking previous timesheets

Use `timesheet_history` to list saved timesheets, `timesheet_read` to read one
week's saved report, `timesheet_audit` to compare a week (or range) against
the supplied entries, and `timesheet_search` to search saved entries. These use a
temporary background browser tab and never touch the open draft. A month-boundary
week that SuiteProjects splits into two timesheet parts is merged in
`timesheet_read` and `timesheet_audit`.

If the requested week is still `Open` (not submitted yet), `timesheet_read` and
`timesheet_audit` report that instead of reading the unsaved draft; use
`timesheet_status` or `timesheet_preview` for the current open week.

History lookup does not depend on the configured week start day: reads find
the week containing the given date and ranges match weeks by overlap. If a
read misses, the error lists the nearest saved weeks. Search only scans saved
reports and reports how many open weeks it skipped.

## Extension did not update after a binary update

The extracted folder refreshes automatically when the MCP server next starts
with the new binary. Restart the MCP client, open the extension popup, and
click **Reload extension**. If the folder still has the old version, run
`suiteprojects-timesheets setup` once and reload the extension on the browser's
extensions page.

## The site changed

Selectors live in `internal/extension/content.js`. The `scripts/lab-*.mjs` helpers use a
separate Playwright Edge profile to inspect the page and iterate on selectors.
They are development tools, not part of the MCP runtime. If the grid markup
changed, update the selectors and bump the extension version.
