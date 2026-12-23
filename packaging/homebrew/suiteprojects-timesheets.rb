cask "suiteprojects-timesheets" do
  arch arm: "arm64", intel: "amd64"

  version "0.3.6"
  sha256 arm:   "da6d56e42e8fefa655ba961acf56dd08f777e9250653c4a7f023e18fa20b497f",
         intel: "ee857c27eed48243712374381b079971e5ed4178cda0bbc2796b6479f55e9680"

  url "https://github.com/psampir/suiteprojects-timesheets-mcp/releases/download/v#{version}/suiteprojects-timesheets-darwin-#{arch}"
  name "SuiteProjects Timesheets MCP"
  desc "MCP server that fills SuiteProjects Pro timesheet drafts"
  homepage "https://github.com/psampir/suiteprojects-timesheets-mcp"

  depends_on :macos

  # The download is a bare executable, not an archive.
  container type: :naked

  # The staged file carries the platform suffix. Link it under the plain command name.
  binary "suiteprojects-timesheets-darwin-#{arch}", target: "suiteprojects-timesheets"

  zap trash: "~/.suiteprojects-mcp"

  caveats <<~EOS
    Run suiteprojects-timesheets setup once. It extracts the browser extension to ~/.suiteprojects-mcp/extension and prints an MCP client snippet using this binary path.
    Load that folder as an unpacked extension in a Chromium based browser (Developer mode), pin it, sign in to SuiteProjects Pro, and open a weekly timesheet.
    Point your MCP client at the binary and restart it. See the homepage for the full setup steps.
  EOS
end
