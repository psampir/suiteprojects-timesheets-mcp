# Setup

## 1. Run setup

Or install with a package manager instead of the manual download (the
binary lands in a different directory, but `setup` prints the MCP snippet
with the correct path either way):

- **macOS/Linux (Homebrew):** `brew install psampir/tap/suiteprojects-timesheets`
- **Windows (Scoop):** `scoop bucket add suiteprojects https://github.com/psampir/suiteprojects-timesheets-mcp`,
  then `scoop install suiteprojects-timesheets`

Download the binary for your platform from the
[latest release](https://github.com/psampir/suiteprojects-timesheets-mcp/releases/latest)
(macOS/Linux: `chmod +x suiteprojects-timesheets-<os>-<arch>`), then run
`setup` once to create your local config (no file is required; entries are
passed directly to the tools by your MCP client/agent):

Put the binary in a stable location first (the MCP client config references
its absolute path, so avoid `Downloads/`):

- **macOS/Linux:** `~/.local/bin/suiteprojects-timesheets` (`mkdir -p ~/.local/bin`, move, `chmod +x`; add `~/.local/bin` to `PATH` for CLI convenience)
- **Windows:** `%LOCALAPPDATA%\Programs\suiteprojects-timesheets\suiteprojects-timesheets.exe`

```sh
suiteprojects-timesheets setup
```

`setup` writes `~/.suiteprojects-mcp/config.json`, extracts the embedded
browser extension to `~/.suiteprojects-mcp/extension`, then prints that path
and a ready-to-paste MCP client snippet.
Useful flags: `--source json --source-path <path>` (optional JSON entries
file; the default is no file at all; entries are passed directly),
`--site-origin <url>`, `--week-starts-on mon|...`, `--json`.

To build it yourself instead (Go 1.24+):

```sh
git clone https://github.com/psampir/suiteprojects-timesheets-mcp.git
cd suiteprojects-timesheets-mcp
go build -trimpath -ldflags "-s -w" -o suiteprojects-timesheets ./cmd/suiteprojects-timesheets
# Cross-compile every release platform into dist/:
make dist
```

## 2. Load the browser extension

1. Open your Chromium browser's extensions page (`edge://extensions` or `chrome://extensions`).
2. Enable **Developer mode**.
3. Click **Load unpacked** and select the directory `setup` extracted (`~/.suiteprojects-mcp/extension`), or the `extension/` folder from a source checkout / release zip.
4. Pin the extension so its icon is visible.

After an update, click **Reload** on the extension card. An unpacked extension
does not update itself.

## 3. Open the timesheet

Sign in to SuiteProjects Pro in your browser and open the weekly timesheet you
want to fill. Keep this tab open and active while the MCP reads or fills; an
inactive tab can suspend the content script and the content script is the part
that sees the grid.

Standard `*.netsuitesuiteprojectspro.com` tenants work automatically. For any
other tenant host, open the extension popup, paste your timesheet URL in the
site field, allow access, and click **Save & Connect**.

## 4. Connect the bridge

The bridge daemon starts automatically on the first bridge tool call (including
`timesheet_bridge_status` and `doctor`; nothing runs in the background just
because an MCP client connected the server) and
exits again after an idle timeout (default 10 minutes). To run it by hand in
the foreground instead:

```sh
suiteprojects-timesheets bridge --wait
```

The command prints:

```text
Bridge listening on 127.0.0.1:37421
Token: <random token>
WebSocket URL: ws://127.0.0.1:37421/?token=<random token>
```

Open the extension popup. Port and token are provisioned by `setup` (it writes
`provision.json` into the extracted extension folder) and adopted
automatically, so the popup should connect on its own. Paste them by hand
only as a fallback (a manually saved token always wins). The status should
change to `connected` and the popup should show the timesheet tab. Note the
daemon is on-demand: `timesheet_bridge_status` starts it on first use, and the
extension reconnects within a few seconds of it coming up.

From an MCP client, call `timesheet_bridge_status`; it returns the same port,
token, extension version, and tab.

## 5. Connect your MCP client

Any stdio MCP client works. The generic snippet (also printed by `setup`):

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

(`setup` prints this snippet with the exact path of the binary you ran; on Windows use the `.exe` path.)

OpenCode users can instead add to `~/.config/opencode/opencode.json`:

```jsonc
{
  "mcp": {
    "servers": {
      "suiteprojects-timesheets": {
        "type": "local",
        "command": ["/absolute/path/to/suiteprojects-timesheets"],
        "pool": true,
        "codemode": true
      }
    }
  }
}
```

Restart the client and check its MCP server list; the server should show
`connected`. If it does not, run `suiteprojects-timesheets doctor`
and check the client logs.

## 6. First fill

1. `timesheet_bridge_status` → confirm the bridge and tab.
2. Pass your entries (or let your agent collect them) to `timesheet_preview` → review rows, totals, and warnings.
3. If a label is `unmapped`, resolve it with `timesheet_projects`/`timesheet_phases`, ask the user whether to
   search past timesheets for the same label, or save a mapping with `timesheet_map`. Preview again.
4. `timesheet_fill` → the extension fills the grid. Nothing is saved.
5. Review the highlighted cells in the browser. If they look right, click
   **Save & Submit** yourself.

## Updating

1. Update the binary with your package manager: `brew upgrade suiteprojects-timesheets`
   (macOS/Linux) or `scoop update suiteprojects-timesheets` (Windows). For a manual
   download, verify `SHA256SUMS`, then replace the binary by rename (copy the new
   file into the same folder under a temporary name, then rename it over the old
   one) instead of copying over it in place while MCP servers run from that path.
   Source checkout users: `git pull && go build -o suiteprojects-timesheets ./cmd/suiteprojects-timesheets`.
2. Restart the MCP client. On startup the server refreshes the extracted extension
   folder when versions differ, preserving the provisioned token, so re-running
   `setup` is only needed after a first install. On the first bridge call after
   the restart the server also replaces a bridge daemon running an older
   version (the extension reconnects on its own), so no manual daemon restart
   is needed. The bridge token stays in
   `~/.suiteprojects-mcp/bridge-token`; the extension keeps its stored token.
3. Open the extension popup. The version line shows the Extension and Server
   versions, and if the red note says newer files are on disk, click
   **Reload extension** to apply.

## Multiple OpenCode sessions

The first process starts the bridge daemon and owns ports `37421` and `37422`.
Later sessions connect to the same daemon as followers. Do not run two owners
on the same ports; if a stale process is stuck, see
[troubleshooting](troubleshooting.md#port-37421-is-already-in-use).

## Uninstall

1. Remove the extension from `edge://extensions`.
2. Remove the MCP entry from the client configuration.
3. Optionally delete `~/.suiteprojects-mcp/` (token, mappings, logs).

The repository itself can then be deleted.
