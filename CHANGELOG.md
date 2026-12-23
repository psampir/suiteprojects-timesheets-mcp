# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.3.11] - 2026-12-23

### Fixed

- **An outdated bridge daemon is replaced automatically after updating.**
  The daemon is a separate long-lived process, so updating the binary and
  restarting the MCP client left a pre-upgrade daemon running the old code:
  its welcome and ping messages carried no server version, the popup could
  not show a Server version, and it never idle-exited while the extension
  stayed connected. The daemon status now reports its own version, and on
  the first bridge call the MCP server shuts down a daemon that is older
  or predates the version field and spawns the current binary instead. A
  daemon newer than the client is kept as is, never downgraded, and
  `timesheet_bridge_status` prints the daemon version it actually talks
  to. The extension reconnects on its own within a few seconds.

## [0.3.10] - 2026-12-23

### Added

- **Popup shows Extension and Server versions.** The server sends its
  version on the bridge welcome and heartbeat, the extension stores it,
  and the popup renders one muted line under the status pill.
  `timesheet_bridge_status` now prints the Server version next to the
  Extension version, so mismatches are visible from the agent side too.
- **Stale loaded extension is hard to miss.** When newer extension files
  are on disk, the popup note names both versions in the error palette
  and the Reload extension button gets a red outline, replacing the old
  muted one-line hint.
- **Windows ARM64 is built and served.** Releases and `make dist` now
  include a native `suiteprojects-timesheets-windows-arm64.exe`, and the
  Scoop manifest serves it under its arm64 architecture block. The amd64
  build keeps working on ARM64 Windows under x86 emulation.

### Changed

- **Update procedure documented in numbered steps.** The setup guide
  carries the canonical sequence (update the binary, restart the MCP
  client so the server refreshes the extracted folder, reload the
  extension from the popup when the red note appears), with short
  versions in the README, on the product page, and in the Scoop notes.

## [0.3.9] - 2026-12-23

### Fixed

- **Fill no longer times out on numbered phase options.** Tenant phase
  options carry numbering prefixes (for example "4: Platform Engineer"),
  while entries from history and mappings usually arrive without them. The
  extension phase picker required exact text equality and waited out its
  timeout on every such fill, and preview slot matching missed existing
  prefixed entries the same way. Phase matching now strips numbering
  prefixes (preferring an exact match, then a unique stripped match) in
  the extension, and preview slot keys use the same normalization as audit.

## [0.3.8] - 2026-12-23

### Changed

- **Homebrew tap now covers Linux.** The tap cask was replaced by a single
  binary formula serving macOS and Linux under the same token and command.
  Users who installed the earlier cask uninstall it first with
  `brew uninstall --cask suiteprojects-timesheets`, then install the formula.
- Install documentation and the product page now present Homebrew and Scoop
  prominently, the Linux panel states its manual-download status, and the
  copy-paste agent setup prompt prefers package managers with the verified
  manual download as fallback.

### Fixed

- Product page headline wrapping and mobile header, entry list, and chat
  table layout issues found in a multi-viewport review.

## [0.3.7] - 2026-12-23

### Added

- **Package manager installs.** macOS users can install and update with
  Homebrew from the `psampir/homebrew-tap` tap, and Windows users with Scoop
  from the in-repo bucket (`scoop bucket add suiteprojects <repo url>`). The
  tap cask self-updates daily from published releases; the Scoop manifest is
  bumped after each release.
- **Extension updates are mostly automatic now.** When the server starts
  with a newer binary, it refreshes the extracted extension folder itself
  (preserving the provisioned token), and the popup shows a note plus a
  **Reload extension** button to apply the new files. No more manual
  `setup` re-runs for updates.

### Changed

- **Popup layout collapsed.** Port, token, and the custom site field sit
  behind a "Connection settings" disclosure; the main view is status, the
  open tab, and the action buttons, with a two-sentence hint.
- **Test hardening.** Domain logic (dates, preview, audit, entries, config,
  formatting) now has a dedicated unit suite parameterized across all week
  start days, package coverage rose from 21.5% to 37.9% with a CI ratchet
  floor, and the bridge wire protocol is covered by integration tests with
  a fake websocket extension. The extracted history logic now lives in a
  shared module with its own unit tests.

### Fixed

- **History lookup no longer assumes Saturday week starts.** Found in pilot
  feedback from a tenant whose weeks start on a different day:
  `timesheet_read` failed to find a week the user plainly had, and
  `timesheet_search` reported zero saved timesheets in a range that did
  contain one. `timesheet_read` now finds the week containing the given
  date, history and search ranges match weeks by overlap instead of by
  start date, and a miss reports the nearest saved weeks so the agent can
  correct itself in one step.
- **Preview, fill, status, and audit align to the actual grid week** instead
  of the configured week start, so tenants with non-Saturday weeks get
  correct diffs and fills. The list parser also falls back to the date cell
  when a row title has no parsable range.
- **Bridge owner status while a follower is connected** no longer reports
  not-connected; the waiting proxy status is now only for followers.

## [0.3.6] - 2026-12-22

### Changed

- **Logo redesigned as waves flowing into a clock.** The entry rows became
  three wave strokes that run into a large clock face (gold hands), in the
  NetSuite petrol palette on the tile. The site header, favicon, and
  screenshot mock brand use the same mark.

## [0.3.5] - 2026-12-22

### Changed

- **Palette switched to NetSuite's own colors.** The logo tile is now a
  `#36677D` to `#264759` gradient with `#94BFCE` entry rows and `#E2C06B`
  clock hands, and the product page, extension popup, fill banner, and
  filled-cell highlights moved from the teal accent to the same petrol
  family (dark schemes use the lighter steel tone for contrast).
- Product screenshots refreshed: the before grid is completely empty and
  filled cells carry the dark notes flag that marks a JIRA ID or
  description.
- The product page Install section now preselects the visitor's own
  platform tab (macOS, Windows, or Linux), and the hero example
  conversation was trimmed to natural user/agent wording.

## [0.3.4] - 2026-12-21

### Changed

- **Logo entry rows now run flush to the tile's left edge.** The three
  rows keep their right alignment, the clock shifted slightly right and
  shrank a touch; updated across the README/site artwork, favicon, mock
  screenshot brand, and regenerated extension icons.

### Fixed

- **Bridge starts reliably on a fresh install.** `timesheet_bridge_status`
  and `doctor` now start the on-demand bridge daemon instead of reporting
  it missing until the first bridge tool call, and `timesheet_status` and
  other bridge tools wait a few seconds for the extension to reconnect
  after a daemon spawn instead of failing the first call.
- **Popup header no longer truncates or shifts.** The status pill moved to
  its own row with a fixed minimum width, so Connected/Connecting/
  Disconnected no longer resize the title block. The open tab is shown as
  its title plus the full tenant host (both wrapping), the last bridge
  error gets its own line, and the custom site URL field wraps its text
  instead of scrolling it out of view.

## [0.3.3] - 2026-12-21

### Changed

- **Logo recolored to the product palette.** The mark (unchanged geometry)
  now uses the teal gradient of the popup/banner design (`#14b8a6 →
  #0f766e` tile, teal-200 entry rows, amber clock hands kept) across the
  README/site logo, favicon, and extension icons. English copy in the
  README, product page, and setup/troubleshooting docs no longer leans on
  em dashes (periods, colons, and commas instead).

## [0.3.2] - 2026-12-21

### Changed

- **Visual refresh (teal friendly).** The extension popup is redesigned
  around the project mark: status pill with dot, compact fields, and a
  light/dark palette that follows the OS color scheme automatically. The
  on-page draft banner is now a teal confirmation card ("Your agent filled
  this draft") and filled cells use a teal highlight that stays legible on
  both light and dark page themes. No behavior or protocol changes.

## [0.3.1] - 2026-12-21

### Fixed

- List-page reads now enrich `openWeeks` from a temporary tab on the list's
  Open layout when the visible list page itself shows no Open rows (e.g. it
  is paged to older weeks), so `timesheet_status` lists the currently open
  weeks instead of reporting none found.

## [0.3.0] - 2026-12-21

### Added

- **Timesheet-list awareness.** When the open tab is the timesheets list
  (`action=paint`) instead of a weekly grid, reads now report the list page
  structurally, and `timesheet_status` (MCP and CLI) answers with the open
  weeks parsed from the list — id, period, and hours — instead of a generic
  grid error. `timesheet_preview` surfaces the same guidance; `fill` still
  refuses until a grid is open.
- **History from the list tab.** History commands (`timesheet_history`,
  `timesheet_read`, `timesheet_audit`, `timesheet_search`) now anchor on the
  timesheets list tab when no weekly grid is open, instead of requiring one.

## [0.2.0] - 2026-12-21

### Added

- **Automatic extension provisioning.** `setup` writes `provision.json`
  (bridge port + token, mode `0600`) into the extracted extension folder;
  the extension adopts it at startup when its storage has no token yet, so
  first-time setup needs no manual port/token pasting. Manual entry remains
  as a fallback and always wins over provisioning.

### Changed

- **On-demand bridge daemon.** The MCP server no longer spawns the daemon at
  startup: it starts lazily at the first bridge tool call and exits after an
  idle timeout (`SUITEPROJECTS_DAEMON_IDLE_MINUTES`, default 10, `0` disables).
  `timesheet_bridge_status` reports "not running yet" without spawning it.
  The foreground `bridge` CLI command is unchanged.

## [0.1.0] - 2026-12-21

Initial public release: a single static Go binary (macOS/Linux/Windows,
amd64/arm64) plus an embedded Chromium browser extension.

### Added

- **File-less entry workflow.** `timesheet_preview`, `timesheet_fill`, and
  `timesheet_audit` accept entries directly (date, label, hours, optional JIRA
  ID/project/phase/notes); the CLI supports `--stdin` and `--entries-file`.
  Your agent collects entries however you work — dictated in chat, extracted
  from your calendar/notes/other apps with its own tools — and the MCP maps,
  previews, and fills. An optional JSON entries file can be configured as a
  fallback source; no file is required.
- **Safe draft fill.** `timesheet_fill` rebuilds the open weekly grid (clearing
  existing rows first, including through the project picker's full-catalog
  search for projects outside the preloaded dropdown), verifies the result
  against the plan, and leaves the draft unsaved. There is no save or submit
  path anywhere in the MCP, CLI, or extension; submitted/approved sheets are
  refused.
- **Preview and mapping.** Read-only preview with daily totals, unmapped
  labels, missing hours, and conflicts against the open timesheet. Labels map
  to an exact Client : Project, Phase, and JIRA ID; explicit project/phase on
  an entry overrides mappings. `timesheet_projects` (incl. full-catalog search)
  and `timesheet_phases` resolve exact option text.
- **History, read-only.** `timesheet_history`, `timesheet_read`,
  `timesheet_audit` (entries vs. saved timesheet: day totals, missing/extra
  entries, hours and notes differences), and `timesheet_search` work through
  temporary background tabs and never touch the open draft; month-boundary
  split weeks are merged. When an entry is unmapped or ambiguous, the agent is
  instructed to ask you before searching history for how similar labels were
  booked, then confirm any candidate mapping with you.
- **Local bridge, any tenant.** A token-gated loopback daemon (WebSocket 37421,
  HTTP 37422) shared by all MCP sessions, plus a Chromium extension (Edge,
  Chrome, Brave, Arc) that drives your signed-in tab. Standard
  `*.netsuitesuiteprojectspro.com` tenants work automatically; any other
  tenant origin can be granted from the extension popup. The extension is
  embedded in the binary and extracted by `setup`.
- **Setup and diagnostics.** `suiteprojects-timesheets setup` writes
  `~/.suiteprojects-mcp/config.json` (entry source, site origin, week start
  day), extracts the extension, and prints an MCP client snippet; `doctor`
  checks config, source, mappings, week start, and the bridge/extension
  connection with per-environment fixes.
- **CLI.** `setup`, `doctor`, `bridge`, `status`, `preview`, `fill`, `parse`,
  `projects`, `phases`, `map`, `mappings`, `unmap`, `history`, `read`, `audit`,
  `search` — same binary as the MCP server (no arguments).
- **Build it yourself:** `go build -o suiteprojects-timesheets ./cmd/suiteprojects-timesheets`
  (Go 1.24+), or `make dist` for cross-compiled binaries of all platforms.
