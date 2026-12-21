// Command suiteprojects-timesheets is an unofficial MCP server (stdio) plus
// CLI that fills NetSuite SuiteProjects Pro weekly timesheet drafts from
// entries supplied directly by the caller. The browser extension is embedded
// and extracted by `setup`.
package main

import (
	"os"

	"github.com/psampir/suiteprojects-timesheets-mcp/internal/app"
)

func main() {
	os.Exit(app.RunMain())
}
