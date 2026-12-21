# Architecture

## Components

| Part | Path | Role |
|---|---|---|
| MCP server | `mcp.go` | Thirteen tools over stdio; takes entries (or the optional JSON entries file) and mappings; calls the bridge. |
| CLI | `cli.go` | Debug and manual surface: setup, doctor, bridge, status, preview, fill, mappings, history. |
| Core | `entries.go`, `mapping.go`, `preview.go`, `audit.go`, `historyfmt.go`, `dates.go`, `week.go`, `logger.go` | Entry normalization/source loading, mapping, preview, audit, dates, week resolution, logging. |
| Bridge daemon | `daemon.go` (`__bridge-daemon`) | Owns the WebSocket server on `37421` and the HTTP API on `37422`. |
| Bridge client | `daemon.go` (`BridgeDaemonClient`) | Starts the daemon if needed and proxies requests over HTTP. |
| Bridge server | `bridge.go` | WebSocket owner/follower used by the daemon and the CLI. |
| Browser extension | `internal/extension/` | Connects to the WebSocket, reads the grid, clears rows and fills cells, removes empty rows. Embedded into the binary (`embed.go`) and extracted by `setup`. |

## Data flow

```mermaid
flowchart TB
    E[Entries from agent<br/>or optional JSON file] --> P[Preview: map + diff]
    MP[(Local mappings)] --> P
    P --> F[Fill payload]
    F --> D[Bridge daemon<br/>HTTP 37422]
    D -->|WebSocket 37421| X[Browser extension]
    X --> T[Signed-in tab]
    T --> G[SuiteProjects Pro grid]
```

The MCP server never talks to the website directly. It sends a command to the
bridge daemon; the extension performs the DOM work in the normal browser tab. The
daemon is shared so every MCP client session uses the same WebSocket and the same
token.

## Bridge protocol

```mermaid
sequenceDiagram
    participant MCP as MCP server
    participant D as Bridge daemon
    participant X as Extension
    participant T as Timesheet tab
    MCP->>D: request(command, payload)
    D->>X: WebSocket request
    X->>T: bridgeCommand
    T-->>X: result
    X-->>D: response
    D-->>MCP: result
```

The extension receives JSON messages:

```json
{ "type": "request", "id": "1", "command": "read", "payload": {} }
```

It replies with:

```json
{ "type": "response", "id": "1", "ok": true, "data": { } }
```

Commands used by the MCP:

| Command | Payload | Result |
|---|---|---|
| `ping` | – | Extension presence. |
| `read` | – | Timesheet id, period, status, total, entries, URL. |
| `projects` | – or `{ query }` | Without a query, preloaded `Client : Project` options and current rows. With `query`, search the full project catalog through the row picker's search popup. |
| `phases` | `project` | Phase options for a project, including search-only projects; temporarily uses a blank row and resets it. |
| `listUrl` | – | The parent timesheets list URL (`action=paint`) from the open grid tab. |
| `listRead` | – | Rows, status tabs, and pager state of the timesheets list page. |
| `listGoto` | `{ page }` | Pager click (`first`, `prev`, `next`, `last`). |
| `reportRead` | – | Parsed timesheet report: status, period, entries with Client : Project, phase, JIRA ID, notes, and hours. |
| `fill` | `weekStart`, `entries`, `overwrite` | Clears existing data rows first; falls back to the project picker search for non-preloaded projects; returns `clearedRows`, `filled`, `rows`, `removedRows`, `skipped`, `totalHours`, `conflicts`, `verification`. |
| `debugRows` | – | Raw row snapshot for selector work. |
| `debugDelete` | – | Empty-row cleanup for selector work. |

`debugRows` and `debugDelete` are development commands. The normal MCP tools do
not expose them.

## History reads

`historyList`, `historyRead`, `historyReadMany`, and `historySearch` are handled
by the background service worker. It reads the parent timesheets list URL from
the open grid tab (or uses the timesheets list tab directly when no grid is
open), opens a temporary inactive tab in the same window, navigates
the list tabs/pager, opens each saved report URL, parses the report, and closes
the temporary tab in a `finally` block. The open weekly draft tab is never
navigated. Only saved reports with `action=report` are read; an `Open` current
week is reported as not submitted instead of reading the unsaved draft.

## Bridge owner and followers

`BridgeServer.start()` tries to listen on `37421`. If the port is already in
use, it opens a control WebSocket to the owner and forwards requests. If the
owner disappears, a follower schedules a promotion and tries to become the
owner again. This is why several MCP client sessions can run at once without a
port conflict.

The daemon process is detached and started by `EnsureDaemon()` (it re-executes the same binary with the hidden `__bridge-daemon` argument); it lives until
the machine reboots or the process is stopped. The token is read from
`~/.suiteprojects-mcp/bridge-token`.

## Security boundaries

- The WebSocket server binds to `127.0.0.1`.
- Connections need the token and an allowed origin (`chrome-extension://`,
  `http://localhost`, or `http://127.0.0.1`).
- The extension has host permission for standard `*.netsuitesuiteprojectspro.com`
  tenants, plus any other tenant origin the user explicitly granted in the popup.
- No passwords, cookies, or session tokens are stored by this project. The
  browser owns the session.
- There is no save or submit command in the protocol.

## Why the extension

The site's grid is a set of native `<select>` elements and inputs inside an
OpenAir form. The `<select>` for a project only contains recently used or
preloaded options; the magnifier next to it opens a search panel whose
autocomplete fetches the full catalog. The extension drives that panel with
DOM events when a project is not among the preloaded options, then lets the
page's own injection callback add the option and load phases. A browser
extension sees the real signed-in page, handles the site's own scripts and
native confirmation popovers, and does not need a second browser profile, a
password, or an API token. The trade-off is that selectors are tied to the site
and must be maintained when the UI changes.

## Empty rows

The extension removes rows whose project cell is still empty. A row with any
content is left alone. SuiteProjects Pro may show a native confirmation popover
after the trash button; the extension handles that popover.
