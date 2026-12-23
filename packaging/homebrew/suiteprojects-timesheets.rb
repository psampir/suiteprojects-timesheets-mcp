class SuiteprojectsTimesheets < Formula
  desc "MCP server that fills SuiteProjects Pro timesheet drafts"
  homepage "https://github.com/psampir/suiteprojects-timesheets-mcp"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/psampir/suiteprojects-timesheets-mcp/releases/download/v0.3.7/suiteprojects-timesheets-darwin-arm64"
      sha256 "887c40c4751e2878548ad212cf9a3ae9b3996d79cae15bac9a5ee1bde6acf4e1"
    end

    on_intel do
      url "https://github.com/psampir/suiteprojects-timesheets-mcp/releases/download/v0.3.7/suiteprojects-timesheets-darwin-amd64"
      sha256 "4ed22f9bc0ef943f0b6d9c57a74908a62381a912cd061467d2822f5e834d1dbb"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/psampir/suiteprojects-timesheets-mcp/releases/download/v0.3.7/suiteprojects-timesheets-linux-arm64"
      sha256 "178df9a254b36b11fac6f355989a0e1e36ef9450ca84f0ba203d46f18a8415bd"
    end

    on_intel do
      url "https://github.com/psampir/suiteprojects-timesheets-mcp/releases/download/v0.3.7/suiteprojects-timesheets-linux-amd64"
      sha256 "41f42f4e8766e4b6ed0e1e3f3dc662629547667d229ee619d4c7cf2bde9e08d7"
    end
  end

  def install
    os = OS.mac? ? "darwin" : "linux"
    arch = Hardware::CPU.arm? ? "arm64" : "amd64"
    bin.install "suiteprojects-timesheets-#{os}-#{arch}" => "suiteprojects-timesheets"
  end

  def caveats
    <<~EOS
      Run suiteprojects-timesheets setup once. It extracts the browser extension to ~/.suiteprojects-mcp/extension and prints an MCP client snippet using this binary path.
      Load that folder as an unpacked extension in a Chromium based browser (Developer mode), pin it, sign in to SuiteProjects Pro, and open a weekly timesheet.
      Point your MCP client at the binary and restart it. See the homepage for the full setup steps.
      If you previously installed the cask with the same name, run `brew uninstall --cask suiteprojects-timesheets` first if brew complains about the name, then install this formula.
    EOS
  end
  test do
    output = shell_output("#{bin}/suiteprojects-timesheets not-a-command 2>&1", 1)
    assert_match "Unknown command", output
  end
end
