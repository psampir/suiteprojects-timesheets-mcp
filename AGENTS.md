# Working notes

Unofficial MCP server (single static Go binary) plus a Chromium extension
that fills SuiteProjects Pro weekly timesheet drafts from entries an agent
supplies. It stops at the draft: there is deliberately no save or submit
path anywhere in the server, CLI, or extension.

## Branches and releases

- `dev` is the working branch. Do all day-to-day development there; never
  commit directly to `main`.
- `main` is releases only. Release sequence:
  1. On `dev`: bump the version (see below), update `CHANGELOG.md`, run the
     checks.
  2. Merge `dev` into `main` (fast-forward while `main` has no unique
     commits), tag `vX.Y.Z` on `main`.
  3. Push `main` and the tag. The tag must match
     `internal/extension/manifest.json` or the release workflow fails.
  4. Watch the Release run, then replace the generated notes with hand
     written ones (`gh release edit vX.Y.Z --notes-file <file>`), download
     the assets to a temp dir, and verify with `sha256sum -c SHA256SUMS`.
  5. Bump `bucket/suiteprojects-timesheets.json` (version and both Windows
     hashes, `64bit` and `arm64`, from the published `SHA256SUMS`), commit on
     `dev`, merge to `main`, and dispatch `update-cask.yml` in
     `psampir/homebrew-tap`; verify the formula version moved. The tap
     workflow is the living source for formula hashes after seeding; do not
     hand-edit them in this repo's `packaging/` copy.
  6. The Pages workflow deploys `site/` on pushes to `main` that touch
     `site/**` or `docs/images/**` (it copies the images in at deploy time).
     Verify the live URL returns 200. macOS is not in the CI matrix because
     GitHub macOS runners queue and get cancelled without starting so often
     that the leg carried no signal, and the ubuntu plus windows CI legs, the
     release workflow test job, and local macOS test/build runs before
     releases are the practical signal.
- If `git push` over SSH authenticates as a different account than the
  repository owner, push over HTTPS with the GitHub CLI credential helper
  instead of debugging SSH keys.

## Version bump checklist

Change all of these together, plus a `CHANGELOG.md` section:

- `internal/app/mcp.go` (`serverVersion`)
- `internal/extension/manifest.json` (`version`)
- `README.md` ("Version X.Y.Z." line)

## Architecture map

Request path: MCP client -> server (stdio) -> bridge daemon (HTTP control
on 37422) -> WebSocket bridge (37421) -> extension background worker ->
content script -> the signed-in SuiteProjects tab.

- `cmd/suiteprojects-timesheets/main.go`: thin entry point into
  `internal/app.RunMain` (no args = MCP server over stdio, subcommand =
  CLI, hidden `__bridge-daemon` = detached daemon).
- `internal/app/mcp.go`: the 13 MCP tools and bridge glue
  (`ensureCurrentBridgeClient` spawns the daemon or replaces an outdated
  one; `describeBridge` backs `timesheet_bridge_status`).
- `internal/app/cli.go`: CLI commands including `setup` and `doctor`.
- `internal/app/bridge.go`: WebSocket server and message protocol
  (welcome/hello/ping/pong/request/response, control role for follower
  servers; welcome and ping carry the daemon version).
- `internal/app/daemon.go`: on-demand daemon lifecycle, idle shutdown,
  HTTP control API (`/status`, `/request`, `/shutdown`).
- `internal/app/config.go`: config loading and env overrides.
- `internal/extension/`: plain-JS Chromium extension, embedded with
  `go:embed` (`embed.go`) and extracted by `setup` into the data dir.
- `site/index.html`: the product page (single file, no build step).

## Bridge daemon and token model

- The daemon is lazy: it spawns on the first bridge tool call (including
  `timesheet_bridge_status`, the preview handler, and CLI commands via
  `withBridge`; `doctor` spawns it too since 0.3.4 but deliberately does
  not replace an existing one). It exits after an idle timeout (default
  10 minutes; `SUITEPROJECTS_DAEMON_IDLE_MINUTES=0` disables), although
  extension pongs every 15 seconds touch its activity timer, so a
  connected extension keeps it alive indefinitely. All MCP sessions share
  one daemon and newcomers join as control followers, unless their own
  version is newer than the daemon's reported `serverVersion` (or the
  daemon predates the field): then the older daemon is shut down via
  `/shutdown` and replaced with the current binary on first bridge use.
  A newer daemon is never downgraded. `timesheet_bridge_status` prints
  the daemon's version, not the follower's.
- Token lives in `<dataDir>/bridge-token` (mode 0600). Never print it in
  chat, logs shared externally, or commits.
- `setup` writes `provision.json` (port + token, 0600) into the extracted
  extension folder. The extension adopts it **only when its storage has no
  token**; a manually saved token always wins. Pitfall: after switching
  installs, a stale token in extension storage silently beats the new
  provisioned one. Fix by removing and re-adding the extension card
  (clears storage) or pasting the current token in the popup.
- Server heartbeats the extension every 15 s; the content script also
  pings the background every 20 s to keep the MV3 worker alive.
- Known issue, not yet fixed in product code: two browser instances
  (e.g. two browser profiles) with the same folder/token fight over the one
  bridge connection, each reconnecting ~3 s after being replaced
  ("replaced by a newer connection" in the daemon log, popup flapping
  Connected/Disconnected). Workaround: run the extension in one browser
  profile only. Intended fix: daemon tells the replaced side it was
  superseded and the loser backs off instead of instant-retrying.

## Configuration and data dir

Data dir defaults to `~/.suiteprojects-mcp` and holds `config.json`,
`bridge-token`, `mappings.json`, `logs/` (one file per day; note hello
lines log full tab URLs including session parameters, keep them local),
and the extracted `extension/` with its `provision.json`.

Env overrides: `SUITEPROJECTS_DATA_DIR`, `SUITEPROJECTS_BRIDGE_PORT`
(default 37421), `SUITEPROJECTS_DAEMON_PORT` (default 37422),
`SUITEPROJECTS_DAEMON_IDLE_MINUTES`, `SUITEPROJECTS_WEEK_START`,
`SUITEPROJECTS_SITE_ORIGIN`, `SUITEPROJECTS_SOURCE_TYPE` /
`SUITEPROJECTS_SOURCE_PATH`, `SUITEPROJECTS_MAPPINGS`,
`SUITEPROJECTS_LOGS`, `SUITEPROJECTS_DEBUG`.

## Tools and entry flow

Thirteen tools: `timesheet_bridge_status`, `timesheet_status`,
`timesheet_preview`, `timesheet_fill`, `timesheet_projects`,
`timesheet_phases`, `timesheet_history`, `timesheet_read`,
`timesheet_audit`, `timesheet_search`, `timesheet_map`,
`timesheet_mappings`, `timesheet_unmap`.

Hard rules:

- Entries are passed directly by the caller (file-less) and that is the
  primary workflow. The optional JSON entries file is only a fallback
  (`sourceType: "json"` + `sourcePath`). A Markdown note format existed
  early on and was deliberately removed; do not re-add note parsing.
- `timesheet_preview` first; `timesheet_fill` refuses unless the open
  sheet is `Open`, rebuilds the draft rows, and reports every cell it
  touched. Nothing is ever saved or submitted by the tool.
- Unmapped labels: ask the user before searching history
  (`timesheet_search`), confirm candidates, then optionally
  `timesheet_map`. Do not guess mappings.

## Extension notes

- Chromium only (Edge, Chrome, Brave, Arc); Firefox is deferred.
- Standard `*.netsuitesuiteprojectspro.com` wildcard is a default host
  permission. Other tenant hosts work by pasting the site URL in the
  popup, which requests that origin at runtime and merges it into the
  stored allowed sites.
- The content script tolerates tabs left open across an extension reload
  by re-injecting itself once (see `sendToTab` in `background.js`).
- History commands can anchor on the timesheets list tab; list reads
  enrich `openWeeks` from a temporary Open-layout tab when needed.
- The popup version line shows the loaded extension version and the
  daemon's Server version (from `welcome`/`ping`); the Server segment is
  hidden when disconnected or when an older daemon sends no version.
  When newer files are on disk than the loaded extension, the popup
  shows a red note naming both versions and a red-outlined Reload
  button.
- Phase selection in `content.js` tolerates tenant numbering prefixes
  (for example `4: Platform Engineer`): exact match first, then a unique
  stripped-prefix match, then a unique inclusion match; ambiguous stays
  unmatched. Plain phase names from history must keep working.
- The English UI is currently required by the DOM selectors.

## Development checks

- `go vet ./... && go test ./...`
- `make build` (local binary), `make dist` (cross-compiled release set)
- `cd scripts && npm install` once, then:
  - `node extension-smoke.mjs`: offline extension/bridge/DOM smoke test
    (popup connection, read, projects, phases, full fill cycle)
  - `node history-unit.mjs`: unit tests for the history row logic in
    `internal/extension/historyrows.js` (shared with the service worker)
  - `node screenshots-fixture.mjs`: regenerates all product screenshots
  - `node render-icons.mjs`: after changing `assets/logo.svg`,
    regenerates extension icons 16/32/48/128
  - Lab scripts (`lab-*.mjs`) inspect the real grid; they need
    `SUITEPROJECTS_BASE_URL` and are development-only. Browser resolution
    is centralized in `scripts/browser.mjs` (`SUITEPROJECTS_BROWSER` /
    `SUITEPROJECTS_EDGE`, PATH, then standard install locations).

## Screenshots, logo, and site

- Screenshots must stay generic demo data (Acme/Globex/Initech/Hooli/
  Stark/Umbrella/Wayne), 1600x1000, seven rows before and after, no
  template rows. The before capture has completely empty hour cells.
  Filled cells whose entry carries a JIRA ID or notes show the dark
  petrol notes flag; grey means no ticket/description. The fixture
  genericizes popup title/host/port visually; the token stays masked. It
  also waits for the Server segment of the popup version line before
  capturing, because a restarted MV3 worker only relearns the daemon
  version from the next heartbeat ping.
- One logo master, `assets/logo.svg`, is rendered into the extension
  icons at every size. The site header, the
  favicon in `site/index.html`, and the fixture's mock brand are separate
  inline copies; update all of them when the mark changes.
- The install prompt text is duplicated in `README.md` (Quick start) and
  `site/index.html` (Install section). Keep the two copies identical.
- The page supports automatic light/dark via `prefers-color-scheme`. The
  hero grid is an interactive before/after slider (IntersectionObserver
  autoplay, draggable handle, keyboard range, Replay button) with the
  demo entry list lighting up in sync; `prefers-reduced-motion` shows the
  final state immediately. Reveals are gated on a `js` class so no-JS
  visitors still see everything.

## Automation gotchas

- `setup` prompts only when stdin is a terminal. Automation should close
  stdin or feed it from `/dev/null`, otherwise the command hangs waiting
  for answers.
- Commands that start the daemon (`doctor`, bridge tools) detach a daemon
  process that inherits stdout. In scripts, redirect output to a file so
  pipe capture does not wait for an EOF that never comes while the daemon
  holds the pipe.
- If the bridge behaves like an older version, check who is listening on
  the bridge and daemon ports (`lsof`, process start time). A stale
  daemon from an older install can hold the ports and shadow the new
  binary; current MCP and CLI bridge calls replace an older or
  versionless daemon automatically, but `doctor` deliberately does not.
- Replace an installed binary by rename (copy to a temp file in the same
  directory, then rename over the target), never by copying over it in
  place while MCP servers run from that path. In-place overwrites make
  macOS SIGKILL new daemon spawns from older server processes (reported
  as "Code Signature Invalid" even though the file verifies fine) until
  the clients restart. Restart MCP clients after replacing the binary.
- Keep profiles and config for unrelated tooling (for example Playwright
  MCP) outside this project's data dir, so deleting or resetting the data
  dir does not break them.

## Known limitations

- Selectors depend on the English SuiteProjects Pro UI and the vendor can
  change them without notice.
- An expired SSO session leaves the tab on the login page; the extension
  then cannot see the grid and the user must sign in again manually.
- Release binaries are unsigned (Gatekeeper/SmartScreen warnings);
  building from source with Go 1.24+ is the documented alternative.
- A separate hours-summary feature was rejected as unnecessary; draft
  accumulation inside the server is deferred until after pilot feedback.
