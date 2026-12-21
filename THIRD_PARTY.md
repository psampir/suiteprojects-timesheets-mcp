# Third-party notices

This project is independent and unofficial. **NetSuite**, **SuiteProjects Pro**,
**OpenAir**, and **Oracle** are trademarks of Oracle Corporation. This project is
not affiliated with, endorsed by, or supported by Oracle.

The extension interacts with the SuiteProjects Pro web interface through the
user's own signed-in Chromium browser session. It ships no Oracle code, does not
bypass authentication, and does not call a private API. Selectors can change
without notice when the site is updated.

## Runtime dependencies

| Package | License | Purpose |
|---|---|---|
| `github.com/coder/websocket` | MIT | Local WebSocket bridge (daemon ⇄ extension) |

The MCP protocol over stdio is implemented directly (JSON-RPC 2.0, newline
delimited); everything else uses only the Go standard library.

## Development dependencies

| Package | License | Purpose |
|---|---|---|
| `playwright-core` | Apache-2.0 | Selector lab scripts only (`scripts/`, not shipped) |
| `tsx` | MIT | Running the lab scripts |

Exact versions are recorded in `go.mod` / `go.sum` (runtime) and
`scripts/package-lock.json` if generated (lab scripts).
