# Security

## Supported versions

The current `0.3.x` line is supported. This is an unofficial community tool,
not a supported Oracle or NetSuite integration.

## Reporting a vulnerability

Open a **private GitHub Security Advisory** in this repository. Do not paste the
bridge token, note contents, timesheet data, cookies, or screenshots of the
signed-in site into a public issue.

## Design

- The bridge binds to `127.0.0.1` only. There is no remote listener.
- The bridge token is generated once in `~/.suiteprojects-mcp/bridge-token`
  with mode `0600`. The extension stores only the port and token in
  `chrome.storage.local`.
- The extension has host permission for the configured SuiteProjects Pro host
  only. It does not read other tabs.
- No password is stored. The extension uses the normal signed-in Edge session.
- There is no save or submit capability in the MCP, the CLI, or the extension.
  The user reviews the draft and clicks **Save & Submit** in the browser.
- Mappings and logs stay local. They can contain client and project names, so
  treat `~/.suiteprojects-mcp/` as private data.

## Operational notes

- Keep the bridge token out of shell history, screenshots, and issue reports.
- Do not expose ports `37421` or `37422` through a proxy or firewall rule.
- If the token leaks, delete `~/.suiteprojects-mcp/bridge-token`, restart the
  bridge, and re-enter the new token in the extension popup.
- The site's session cookie belongs to Edge. Signing out of Edge signs the
  extension out too.
