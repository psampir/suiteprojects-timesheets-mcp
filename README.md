<p align="left">
  <img src="assets/logo.svg" width="96" height="96" alt="SuiteProjects Timesheets MCP icon">
</p>

# SuiteProjects Timesheets MCP

An unofficial MCP server that fills **NetSuite SuiteProjects Pro (formerly OpenAir)** weekly timesheet drafts from entries your agent supplies. It talks to your normal Chromium browser through a small local extension, so it uses your existing signed-in session: no separate browser profile, no stored password, and no API credentials.

**Product page:** https://psampir.github.io/suiteprojects-timesheets-mcp/

> **Unofficial.** Not affiliated with or endorsed by Oracle, NetSuite, or SuiteProjects Pro. It drives your own signed-in tab; use it on your own account and follow your employer's policies.
>
> **It cannot save or submit a timesheet.** The extension fills the grid and leaves the draft unsaved. You review the highlighted cells and click **Save & Submit** yourself.
>
> Deeper references: setup and troubleshooting in [docs/setup.md](docs/setup.md) and
> [docs/troubleshooting.md](docs/troubleshooting.md); the design is in
> [docs/architecture.md](docs/architecture.md); security model and diagnostic
> handling in [docs/security.md](docs/security.md) and [SECURITY.md](SECURITY.md).

## What it does

- Takes entries directly (`entries` argument): your agent collects them however you work (dictated in chat, extracted from your calendar/notes/other apps with its own tools), and the MCP maps, previews, and fills. No file required.
- Optionally loads entries from a JSON file you configure (`setup --source json --source-path <path>`).
- Maps each entry label (a Jira key or an alias) to an exact **Client : Project**, **Phase**, and **JIRA ID**, or takes the exact project/phase straight from the entry.
- Searches the full SuiteProjects project catalog through the picker popup, including projects that are not among the preloaded dropdown options, and resolves their phases.
- Reads saved timesheets and searches their history through temporary background tabs, compares them with the supplied entries (`audit`), and leaves the open draft untouched.
- Shows a read-only preview with daily totals, unmapped labels, missing hours, and conflicts against the open timesheet.
- Fills the weekly grid in the open tab, including the per-cell **JIRA ID** field.
- Removes trailing empty draft rows, so the grid does not grow every week.
- Stops at the draft. There is no save or submit path in the MCP, the CLI, or the extension.

## Screenshots

Demo data (Acme/Globex). Popup and banner are the real extension UI; the grid page is a mock at a fake tenant hostname.

<p>
  <img src="docs/images/popup-light.png" width="300" alt="Extension popup connected, light theme">
  <img src="docs/images/popup-dark.png" width="300" alt="Extension popup connected, dark theme">
</p>

<img src="docs/images/grid-before.png" alt="Weekly grid before fill">

<img src="docs/images/grid-filled.png" alt="Weekly grid after fill: teal banner and highlighted filled cells">

<img src="docs/images/grid-dialog.png" alt="Time-entry dialog with JIRA ID and notes over the filled grid">

## How it works

```mermaid
flowchart LR
    U[User] --> A[Agent / MCP client]
    A -->|entries| M[MCP server]
    J[(Optional JSON entries file)] -.-> M
    MP[(Local mappings)] -.-> M
    M -->|HTTP 37422| D[Bridge daemon]
    D -->|WebSocket 37421| E[Browser extension]
    E --> T[SuiteProjects tab]
    T --> G[Weekly grid<br/>draft only, no submit]
```

The MCP server takes entries (directly, or from the optional configured JSON entries file), resolves them against the local mappings, then sends a `read` or `fill` command to the bridge daemon. The daemon is spawned on demand by the first bridge tool call (nothing runs in the background just because a client connected the server), owns WebSocket port `37421` and HTTP port `37422`, and exits again after an idle timeout (default 10 minutes, `SUITEPROJECTS_DAEMON_IDLE_MINUTES=0` disables it); every MCP session shares the same daemon instead of fighting over the ports. The extension connects from the SuiteProjects Pro tab and performs the DOM work. Everything is loopback-only.

The bridge token is generated once in `~/.suiteprojects-mcp/bridge-token` (mode `0600`). The extension stores only the port and token in `chrome.storage.local`.

## Safety

- **No submit path.** No MCP tool, CLI command, or extension message can click Save or Save & Submit.
- **Open timesheets only.** `timesheet_fill` refuses unless the open sheet status is `Open`.
- **Preview first.** `timesheet_preview` is read-only; `timesheet_fill` reports every cell it touched.
- **No credentials.** The extension uses your existing browser session. It does not read or store your password.
- **Local bridge.** The daemon binds to `127.0.0.1` and requires the token.
- **Rebuilds the draft.** `timesheet_fill` clears the existing data rows in the open week before adding the entries, so the result matches the plan (including changed mappings). Nothing is saved until you click **Save & Submit**.

## Requirements

- macOS, Windows, or Linux with a Chromium-based browser (Edge, Chrome, Brave, Arc; tested on macOS/Edge).
- Nothing else: the server is a single static binary (no Node.js, Python, or other runtime). Building from source needs Go 1.24+.
- A SuiteProjects Pro account with weekly timesheets (any tenant; the English UI is currently required by the DOM reader).
- No file required: your agent passes entries directly. An optional JSON entries file can be configured as a fallback (`setup --source json --source-path <path>`).

## Quick start

Download the binary for your platform from the [latest release](https://github.com/psampir/suiteprojects-timesheets-mcp/releases/latest), put it somewhere stable (your MCP client config will reference this absolute path, so avoid `Downloads/`), then run `setup` from that location:

- **macOS/Linux:** `~/.local/bin/suiteprojects-timesheets` (per-user, no admin rights; `mkdir -p ~/.local/bin`, move, `chmod +x`). Add `~/.local/bin` to your `PATH` if you also want the CLI handy (on macOS: `export PATH="$HOME/.local/bin:$PATH"` in `~/.zprofile`).
- **Windows:** `%LOCALAPPDATA%\Programs\suiteprojects-timesheets\suiteprojects-timesheets.exe` (per-user, no admin rights).

Or install the same binary with a package manager (macOS/Linux: `brew install psampir/tap/suiteprojects-timesheets`; Windows with [Scoop](https://scoop.sh): `scoop bucket add suiteprojects https://github.com/psampir/suiteprojects-timesheets-mcp` then `scoop install suiteprojects-timesheets`), then continue with `setup` below either way.

```sh
suiteprojects-timesheets setup   # writes ~/.suiteprojects-mcp/config.json, extracts the extension
```

`setup` writes the config, extracts the embedded browser extension to `~/.suiteprojects-mcp/extension`, and prints a ready-to-paste MCP snippet with this binary's path. Then load the extension in your browser (next section after the agent prompt below).

Setup is only step 1 of 3. The remaining steps are loading the browser extension and pointing your MCP client at the binary. If you would rather let your agent do steps 1 and 3, the prompt below covers the whole setup; loading the extension in your browser and restarting the client stay manual either way.

### Or let your agent do the setup

Copy this prompt into your AI assistant (the client you already use). It downloads the right binary, verifies its checksum, installs it, runs setup, and adds the server to its own client config. The only manual steps left for you are loading the browser extension and restarting the client:

```text
Set up the SuiteProjects Timesheets MCP server on this machine.

1. Install the binary, preferring a package manager when available:
   - macOS or Linux with Homebrew: brew install psampir/tap/suiteprojects-timesheets
   - Windows with Scoop: scoop bucket add suiteprojects https://github.com/psampir/suiteprojects-timesheets-mcp (once), then scoop install suiteprojects-timesheets
   - Otherwise download from https://github.com/psampir/suiteprojects-timesheets-mcp/releases/latest the binary matching this OS/architecture:
     - macOS Apple Silicon: suiteprojects-timesheets-darwin-arm64
     - macOS Intel: suiteprojects-timesheets-darwin-amd64
     - Linux x86_64: suiteprojects-timesheets-linux-amd64
     - Linux ARM64: suiteprojects-timesheets-linux-arm64
     - Windows x86_64: suiteprojects-timesheets-windows-amd64.exe
     - Windows ARM64: suiteprojects-timesheets-windows-arm64.exe
     Also download SHA256SUMS and verify the binary (sha256sum -c SHA256SUMS) before running it. If verification fails, stop and tell me.
2. Confirm the binary runs from a stable path (the package manager bin directory, or for a manual install macOS/Linux: ~/.local/bin/suiteprojects-timesheets, chmod +x; Windows manual: %LOCALAPPDATA%\Programs\suiteprojects-timesheets\suiteprojects-timesheets.exe). Do not leave a manual download in Downloads.
3. Run: suiteprojects-timesheets setup
   It writes ~/.suiteprojects-mcp/config.json, extracts the browser extension, and prints an MCP client snippet with the correct absolute path.
4. Add this server to YOUR OWN MCP client configuration (the client you are running in now), using the snippet from step 3 and your client's correct format (e.g. OpenCode uses mcp.servers with command as an array). Show me the exact config entry before writing it.
5. Tell me to: (a) load the extracted extension folder printed by setup as an unpacked extension in my browser (edge://extensions or chrome://extensions, Developer mode), (b) open my weekly timesheet tab, and (c) restart/reconnect this client so the new MCP server loads.
6. After I confirm those steps, call timesheet_bridge_status (this starts the bridge daemon on first use; if it reports not connected, wait a few seconds and call it again), then run: suiteprojects-timesheets doctor
   and report anything that still needs my manual action. Do not click Save or Save & Submit anywhere.
```

## Set up the browser extension

1. Open `edge://extensions` or `chrome://extensions`, enable **Developer mode**, click **Load unpacked**, and select the directory `setup` extracted (`~/.suiteprojects-mcp/extension`; on Windows: `%USERPROFILE%\.suiteprojects-mcp\extension`), or the `internal/extension/` folder from this repository / the release zip.
2. Open the SuiteProjects Pro weekly timesheet in that browser. Keep this tab open while filling; the daemon's 15 s WebSocket heartbeat keeps the extension service worker connected even when the popup is closed.
3. Click the extension icon: port and token are provisioned by `setup` (written into the extracted folder) and adopted automatically, so the popup should connect on its own. (Manual entry remains as a fallback; a manually saved token always wins.) After updating the binary, the server refreshes the extracted folder automatically on the next client restart; the popup then shows a note and a **Reload extension** button to apply the new files.
4. Run `timesheet_bridge_status` to confirm the bridge sees the tab. It starts the daemon on first use, so if the popup still shows disconnected, wait a few seconds and call it again.

Standard `*.netsuitesuiteprojectspro.com` tenants work automatically. For any other tenant host, paste your timesheet URL into the popup's site field and allow access. No code edits.

## Connect your MCP client

This assumes the browser extension is already loaded and connected (previous section). Any stdio MCP client works (OpenCode, Claude Desktop/Code, Cursor, VS Code, ...):

```json
{
  "mcpServers": {
    "suiteprojects-timesheets": {
      "command": "/absolute/path/to/suiteprojects-timesheets",
      "args": []
    }
  }
}
```

On Windows use the `.exe` path, e.g. `"C:\\path\\to\\suiteprojects-timesheets.exe"`. OpenCode users can use the same command under `mcp.servers` (with its `pool`/`codemode` flags if desired). Restart the client and confirm the server shows `connected`.

## Updating

1. Update the binary: `brew upgrade suiteprojects-timesheets` (macOS/Linux) or `scoop update suiteprojects-timesheets` (Windows); manual installs verify `SHA256SUMS` and replace by rename (temp file, then rename over), not copy over in place.
2. Restart the MCP client: on startup the server refreshes the extracted extension folder when versions differ and replaces a bridge daemon running an older version, so no manual daemon restart is needed.
3. Open the extension popup: the version line shows the Extension and Server versions, and if the red note says newer files are on disk, click **Reload extension** to apply.

Details in [docs/setup.md](docs/setup.md#updating).

## Entries

Entries are passed directly to `timesheet_preview` / `timesheet_fill` / `timesheet_audit` (or via CLI `--stdin` / `--entries-file`, or the optional configured JSON file):

```json
{
  "entries": [
    { "date": "2026-12-01", "label": "ACME-1904", "hours": 1 },
    { "date": "2026-12-01", "label": "Internal - K8s course", "hours": 2, "notes": "Course" },
    { "date": "2026-12-02", "label": "ACME-2103 - Content refresh", "hours": 4 }
  ]
}
```

- `label` is a Jira key (`ACME-1904`, extracted from the label when present) or a free-form alias resolved through local mappings. An entry may instead carry exact `clientProject` and `phase` values, which take precedence over mappings.
- `hours` is required and must be greater than 0. Explicit entries are filled by default; `done: false` marks an entry as not yet completed for `includeIncomplete` / `--include-incomplete` flows.
- The timesheet week start day is tenant configuration (`weekStartsOn`, Saturday by default; set it in `config.json` or via `setup`). `week` arguments accept any date in the week (`YYYY-MM-DD` or `DD.MM.YYYY`); without one, the week is derived from the entries or the open timesheet.

## Tools

| Tool | Arguments | What it does |
|---|---|---|
| `timesheet_bridge_status` | – | Port, token, extension version, open tab. |
| `timesheet_status` | `week?` | Read the open sheet: status, total, entries. |
| `timesheet_preview` | `entries?, week?, includeIncomplete?` | Read-only plan and diff for the supplied entries (or the optional configured JSON entries file). |
| `timesheet_projects` | `query?` | List preloaded row options, or search the full project catalog through the picker popup. |
| `timesheet_phases` | `project` | List the exact phase options for a `Client : Project`, including search-only projects. |
| `timesheet_history` | `from?, to?, limit?, status?` | List saved timesheets with period, status, hours, and ID. Read-only. |
| `timesheet_read` | `week` | Read a saved timesheet report for a week: entries, JIRA ID, notes, hours. Read-only. |
| `timesheet_audit` | `entries?, week?` or `from?`, `to?` | Compare entries (or the optional configured JSON entries file) with the saved timesheet(s): day totals, missing/extra entries, hours and notes differences. Read-only. |
| `timesheet_search` | `query, from?, to?, limit?` | Search saved entries across recent timesheets. Read-only. |
| `timesheet_fill` | `entries?, week?, overwrite?, force?, includeIncomplete?` | Rebuild the grid (clear rows, add entries); never saves. When an entry is unmapped/ambiguous, the agent is instructed to ask you before searching your timesheet history for how similar labels were booked. |
| `timesheet_map` | `label, clientProject, phase, jiraId?, notes?` | Add or replace a mapping. |
| `timesheet_mappings` | `json?` | List mappings. |
| `timesheet_unmap` | `label, confirm` | Remove a mapping (requires `confirm: true`). |

Time entry details (JIRA ID and notes) come from saved reports; history commands
open a temporary background tab and close it afterwards, so the open weekly
draft is never navigated away. Month-boundary weeks split into two timesheet
parts are merged in `timesheet_read` and `timesheet_audit`.

Typical agent flow:

1. `timesheet_bridge_status` → confirm the extension is connected.
2. `timesheet_preview` → review rows, totals, and warnings.
3. `timesheet_projects` with a query, then `timesheet_phases`, to get exact option text when a label is unmapped.
4. `timesheet_map` → resolve any unmapped label.
5. `timesheet_fill` → rebuild the draft (clear rows, add entries) and report conflicts.
6. Review in the browser and click **Save & Submit** yourself.
7. Optional: `timesheet_history`, `timesheet_read`, `timesheet_audit`, and `timesheet_search` to inspect saved past timesheets and compare them with the entries.

## CLI

The CLI is a secondary surface for debugging; the MCP is the main interface.

```sh
suiteprojects-timesheets bridge --wait
suiteprojects-timesheets status --week 2026-12-01
suiteprojects-timesheets preview --week 2026-12-01 --no-bridge
echo '{"entries":[{"date":"2026-12-01","label":"ACME-1904","hours":2}]}' | suiteprojects-timesheets preview --stdin
suiteprojects-timesheets fill --week 2026-12-01
suiteprojects-timesheets parse --week 2026-12-01 --json
suiteprojects-timesheets map --label ACME-1904 --project "Acme : Acme - Platform 2026" --phase "Platform Engineer"
suiteprojects-timesheets mappings
suiteprojects-timesheets unmap --label ACME-1904
suiteprojects-timesheets projects
suiteprojects-timesheets projects --query "platform"
suiteprojects-timesheets phases --project "Acme : Acme - Platform 2026"
suiteprojects-timesheets history --limit 10
suiteprojects-timesheets read --week 2026-12-05
suiteprojects-timesheets audit --week 2026-12-05
suiteprojects-timesheets search --query "K8s course"
```

`projects` without `--query` reads only the options embedded in the open
timesheet grid. `--query` uses the project picker's search popup and queries the
full catalog. `fill` and `phases` fall back to the same picker search
automatically when a mapped `Client : Project` is not among the preloaded
options, so search-only projects fill without manual selection.

`fill` saves nothing: it rebuilds the open grid (clearing existing rows first) and leaves the draft for review. `debugrows` and `debugdelete` are internal development commands; they are not part of the normal flow.

## Configuration

Settings live in `~/.suiteprojects-mcp/config.json` (written by `suiteprojects-timesheets setup`): optional `sourceType` (`none` default, `json`), `sourcePath`, `siteOrigin`, and `weekStartsOn` (`saturday` default). Environment variables override the file:

| Variable | Default | Purpose |
|---|---|---|
| `TIMESHEET_SOURCE_TYPE` | from config file | `none` or `json` entry source. |
| `TIMESHEET_SOURCE_PATH` | from config file | Path of the optional JSON entries file (`~` and `$VAR` expanded). |
| `SUITEPROJECTS_DATA_DIR` | `~/.suiteprojects-mcp` | Token, mappings, logs, config. |
| `SUITEPROJECTS_WEEK_START` | `saturday` | First day of the tenant timesheet week (`mon`…`sun`). |
| `SUITEPROJECTS_SITE_ORIGIN` | from config file | SuiteProjects tenant origin, used by diagnostics. |
| `SUITEPROJECTS_MAPPINGS` | `<dataDir>/mappings.json` | Mapping file. |
| `SUITEPROJECTS_LOGS` | `<dataDir>/logs` | Logs and audit. |
| `SUITEPROJECTS_BRIDGE_PORT` | `37421` | WebSocket bridge port. |
| `SUITEPROJECTS_DAEMON_PORT` | `37422` | HTTP daemon port. |
| `SUITEPROJECTS_DAEMON_IDLE_MINUTES` | `10` | Auto-spawned daemon exits after this many idle minutes (`0` = never). |
| `SUITEPROJECTS_DEBUG` | unset | `1` enables debug logging. |

Mappings are local and never leave the machine. `mappings.example.json` shows the shape; the real file is `~/.suiteprojects-mcp/mappings.json` and is gitignored.

## Development

Build from source (Go 1.24+):

```sh
go build -trimpath -ldflags "-s -w" -o suiteprojects-timesheets ./cmd/suiteprojects-timesheets
# or simply: make build
```

Cross-compile release binaries for every supported platform (`dist/`):

```sh
make dist
# GOOS=windows GOARCH=amd64 go build -o suiteprojects-timesheets-windows-amd64.exe ./cmd/suiteprojects-timesheets
# GOOS=linux GOARCH=arm64 go build -o suiteprojects-timesheets-linux-arm64 ./cmd/suiteprojects-timesheets
```

```sh
go vet ./...
go test ./...
```

The test suite is offline: it covers entries, mappings, preview, audit, and config, and never touches SuiteProjects Pro. Layout (single Go module):

```
cmd/suiteprojects-timesheets/
  main.go           # binary entry point (delegates to internal/app)
internal/app/
  mcp.go            # MCP stdio protocol and the thirteen tools
  cli.go            # setup / doctor / bridge / status / preview / fill / ... commands
  config.go         # config file, data, mappings and log paths
  bridge.go         # WebSocket bridge server (owner/follower) and token
  daemon.go         # bridge daemon (HTTP control API) and daemon client/spawn
  entries.go        # entry normalization, optional JSON source, parsed grouping
  mapping.go        # label mappings and direct-entry resolution
  preview.go        # preview plan, slot matching, table formatting
  audit.go          # entries-vs-saved-timesheet audit
  historyfmt.go     # history/report/search formatting
  dates.go, week.go # date helpers and week resolution
  logger.go         # daily file logging
  *_test.go         # offline Go test suite
internal/extension/ # Manifest V3 Chromium extension (JS): background, content, popup, icons;
                    # embedded into the binary (embed.go), extracted by `setup`
assets/             # logo.svg
scripts/lab-*.mjs   # Playwright reverse-engineering helpers (dev only, own package.json)
scripts/extension-smoke.mjs # offline extension smoke test (dev only)
```

`scripts/lab-*.mjs` are not needed to use the MCP; they drive a separate Playwright browser profile (set `SUITEPROJECTS_BASE_URL`) to inspect the site while developing selectors. They are excluded from the normal workflow.

## Troubleshooting

| Symptom | Fix |
|---|---|
| `Bridge: not connected` | Open the timesheet tab and click the extension → **Save & Connect**. Service workers sleep; **Reconnect** wakes it. |
| `Bridge port 37421 is already in use` | A stale process owns the port. `lsof -nP -iTCP:37421 -sTCP:LISTEN`, stop that PID, then restart the MCP. The shared daemon should normally own it. |
| The open timesheet is … but the requested week starts … | Open the requested week in Edge; the tool refuses to fill a different week. |
| `The timesheet is Submitted; only Open timesheets can be filled` | Submitted/approved sheets are read-only. |
| Empty rows stay behind | Reload the extension so row cleanup is active. A native confirm popover can appear after deleting a row; click **OK**. |
| Requests time out | Keep the timesheet tab active; an inactive tab can suspend the content script. |
| `Entries source not found` | Run `suiteprojects-timesheets setup`, set `TIMESHEET_SOURCE_PATH`, or pass `entries` directly (no file needed). |
| A month-boundary week is split | The site may split a Saturday–Friday week into two sheets; fill each side separately. |

More detail: [docs/troubleshooting.md](docs/troubleshooting.md).

## Status

Version 0.3.11. The site is a moving target: selectors can change without notice, and the extension is intentionally limited to filling the draft. It is not a supported Oracle/NetSuite integration.

## License

MIT; see [LICENSE](LICENSE). `Copyright (c) 2026 Pawel Sampir`.

NetSuite, SuiteProjects Pro, OpenAir, and Oracle are trademarks of Oracle Corporation. This project is independent and unofficial; see [THIRD_PARTY.md](THIRD_PARTY.md).
