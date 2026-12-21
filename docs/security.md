# Security

## What this project stores

| Data | Where | Notes |
|---|---|---|
| Bridge token | `~/.suiteprojects-mcp/bridge-token` | Mode `0600`; local secret. |
| Extension settings | `chrome.storage.local` | Port and token only. |
| Mappings | `~/.suiteprojects-mcp/mappings.json` | Client, project, phase, JIRA ID, notes. |
| Logs | `~/.suiteprojects-mcp/logs/` | May contain labels and project names. |
| Entries file (optional JSON source) | Configured `sourcePath` / `TIMESHEET_SOURCE_PATH` | Your entries; never committed. |
| Config | `~/.suiteprojects-mcp/config.json` | Entry source, site origin, week start. |

The project does **not** store your password, session cookie, or SuiteProjects
Pro API token. The extension uses the session that Edge already has.

## Boundaries

- The bridge binds to `127.0.0.1`. It is not reachable from the LAN.
- The WebSocket requires the token and an allowed origin.
- The extension has host permission only for the configured SuiteProjects Pro
  host; it does not read other tabs.
- The MCP server has no network listener; it speaks stdio to the client and
  HTTP to the local daemon only.
- No telemetry is sent anywhere.

## No submit path

The extension can read the grid and fill cells. It cannot click **Save** or
**Save & Submit**. The MCP has no submit tool, and the CLI has no submit
command. This is intentional: a human reviews the draft and submits it.

## Handling a leaked token

If the token appears in a screenshot, a log, or a chat:

```sh
rm ~/.suiteprojects-mcp/bridge-token
# restart the MCP/bridge; a new token is generated
```

Then open the extension popup, paste the new token, and click **Save & Connect**.

## Sharing diagnostics

A useful report includes:

- the exact error text,
- the extension version from `edge://extensions`,
- the output of `timesheet_bridge_status` with the token redacted,
- the relevant lines from `~/.suiteprojects-mcp/logs/`, with client and project
  names redacted.

Do not include the bridge token, the entries you supplied, timesheet screenshots, cookies,
or the full HTML of the signed-in page.
