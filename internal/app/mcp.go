package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const serverVersion = "0.3.11"

const historySearchGuidance = "If any entry is unmapped or you are unsure how it should be booked, do not guess: ask the user whether you should " +
	"search their saved timesheet history for how they booked a similar label before (timesheet_search). If they agree, " +
	"search by the Jira key/label, present the matching Client : Project / Phase / JIRA ID from history, confirm the " +
	"choice with the user, and only then optionally save it with timesheet_map."

const mcpInstructions = "Fill SuiteProjects Pro (OpenAir) timesheets through a local browser extension. The MCP can read the timesheet and fill the grid, but it cannot save or submit; the user reviews and clicks Save & Submit in the browser.\n\n" +
	"Entries are supplied directly by the caller (file-less workflow): collect them however the user works — dictated in chat, extracted by you from their calendar, notes, or another app using your own tools, or passed as a structured list — then pass them as `entries` to timesheet_preview/timesheet_fill. An optional JSON entries file can be configured as a fallback source and is only used when no entries are passed.\n\n" +
	historySearchGuidance + "\n\n" +
	"Prefer timesheet_preview before any fill, and use timesheet_projects/timesheet_phases to resolve exact option text when unsure."

var (
	mcpConfig *AppConfig
	mcpBridge *BridgeDaemonClient
)

// bridgeClient returns the cached daemon client, creating it (and the token
// file) on first use. The daemon itself is spawned lazily by the first
// bridge tool call (including timesheet_bridge_status).
func bridgeClient() *BridgeDaemonClient {
	if mcpBridge == nil {
		mcpBridge = NewBridgeDaemonClient(mcpConfig)
	}
	return mcpBridge
}

type toolResult struct {
	Text    string
	IsError bool
}

func ok(text string) toolResult   { return toolResult{Text: text} }
func fail(text string) toolResult { return toolResult{Text: text, IsError: true} }
func errResult(err error) toolResult {
	return fail(err.Error())
}

func loadToolEntries(entries []TimeEntryInput) ([]TimeEntryInput, error) {
	if len(entries) > 0 {
		return entries, nil
	}
	loaded, err := LoadSource(mcpConfig)
	if err != nil {
		return nil, err
	}
	if loaded.Kind == "none" {
		return nil, fmt.Errorf("no entries were passed and no JSON entries file is configured. Pass entries directly (date, label, hours), " +
			"or run `suiteprojects-timesheets setup` to optionally configure a JSON entries file")
	}
	return loaded.Entries, nil
}

func resolveEntriesWeek(entries []TimeEntryInput, raw string) (string, error) {
	return ResolveWeekStartFromEntries(entries, raw, mcpConfig.WeekStartsOn)
}

// ensureCurrentBridgeClient returns a client backed by a daemon running
// this binary's version (or a newer one). An unreachable daemon is spawned
// via EnsureDaemon. A reachable daemon older than this binary, including
// one predating the version field, is shut down and replaced by spawning
// the current binary; a daemon at this version or newer is kept as is.
func ensureCurrentBridgeClient(config *AppConfig) (*BridgeDaemonClient, error) {
	client := NewBridgeDaemonClient(config)
	status, err := client.Status()
	if err != nil {
		return EnsureDaemon(config)
	}
	if !daemonNeedsReplacement(status.ServerVersion, serverVersion) {
		return client, nil
	}
	oldVersion := status.ServerVersion
	// Tolerate shutdown errors: a racing client may already have shut
	// the daemon down while replacing it.
	_ = client.Shutdown()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		next, serr := client.Status()
		if serr != nil {
			break
		}
		if next.ServerVersion != oldVersion {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	spawned, serr := EnsureDaemon(config)
	if serr != nil {
		// Degrade to the existing flow if a daemon is answering again
		// (for example a racing spawn won), otherwise report the failure.
		if _, serr2 := client.Status(); serr2 == nil {
			return client, nil
		}
		return nil, serr
	}
	return spawned, nil
}

func describeBridge() string {
	client := bridgeClient()
	// timesheet_bridge_status is itself a bridge tool, so it may start the
	// daemon (on-demand start on first bridge use) or replace one running
	// an older version. The extension reconnects on its own cycle within a
	// few seconds of the daemon coming up.
	if spawned, serr := ensureCurrentBridgeClient(mcpConfig); serr == nil && spawned != nil {
		client = spawned
		mcpBridge = client
	}
	status, err := client.Status()
	if err != nil {
		return strings.Join(nonEmpty([]string{
			"Bridge daemon: **not running** (it could not be started).",
			fmt.Sprintf("Port: `%d`", bridgePort()),
			fmt.Sprintf("Token: `%s`", client.Token),
			"Load the unpacked extension (run `suiteprojects-timesheets setup` for its path) in your browser and open the SuiteProjects Pro weekly timesheet; it connects as soon as the daemon is up.",
		}), "\n")
	}
	if !status.Connected {
		lines := []string{
			"Bridge: **not connected**.",
			fmt.Sprintf("Port: `%d`", status.Port),
			fmt.Sprintf("Token: `%s`", status.Token),
		}
		if status.LastDisconnect != nil {
			line := fmt.Sprintf("Last disconnect: %s (code %d", status.LastDisconnect.At, status.LastDisconnect.Code)
			if status.LastDisconnect.Reason != "" {
				line += ", " + status.LastDisconnect.Reason
			}
			lines = append(lines, line+")")
		}
		lines = append(lines, "",
			"Load the unpacked extension (run `suiteprojects-timesheets setup` for its path) in your browser, open the SuiteProjects Pro weekly timesheet, then paste the port and token into the extension popup.",
			fmt.Sprintf("WebSocket URL: `%s`", status.WSURL),
			"The token is a local secret; keep it in the extension popup.",
		)
		return strings.Join(nonEmpty(lines), "\n")
	}
	daemonVersion := status.ServerVersion
	if daemonVersion == "" {
		daemonVersion = serverVersion
	}
	lines := []string{"Bridge: **connected**.", fmt.Sprintf("Port: `%d`", status.Port), "Server: " + daemonVersion}
	if status.Client != nil {
		if status.Client.Version != nil {
			lines = append(lines, "Extension: "+*status.Client.Version)
		}
		if status.Client.URL != nil {
			lines = append(lines, "Tab: "+*status.Client.URL)
		}
		if status.Client.Title != nil {
			lines = append(lines, "Title: "+*status.Client.Title)
		}
	}
	return strings.Join(lines, "\n")
}

func nonEmpty(lines []string) []string {
	out := []string{}
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func requireBridge() (*BridgeDaemonClient, error) {
	// On-demand: spawn the daemon now if none is running, replace one
	// running an older version, and keep one at this version or newer.
	client, err := ensureCurrentBridgeClient(mcpConfig)
	if err != nil {
		return nil, fmt.Errorf("could not start the bridge daemon: %w", err)
	}
	mcpBridge = client
	status, err := client.Status()
	if err != nil {
		return nil, err
	}
	if !status.Connected {
		// The daemon may have just been spawned or replaced: the
		// extension reconnects on its own cycle (a few seconds), so wait
		// briefly for it instead of failing the first call after a spawn.
		deadline := time.Now().Add(15 * time.Second)
		for {
			status, err = client.Status()
			if err != nil {
				return nil, err
			}
			if status.Connected || time.Now().After(deadline) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	if !status.Connected {
		return nil, fmt.Errorf("the browser bridge is not connected. Call `timesheet_bridge_status` for the port/token, then load the extension and paste them into its popup")
	}
	return client, nil
}

func formatTimesheet(info TimesheetInfo) string {
	lines := []string{
		fmt.Sprintf("Timesheet %s · %s → %s", strOr(info.TimesheetID, "?"), strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?")),
		fmt.Sprintf("Status: %s · Total: %s", strOr(info.Status, "?"), fmtHours(info.TotalHours)),
		"URL: " + info.URL,
	}
	if len(info.Entries) > 0 {
		lines = append(lines, "", "| Date | Client : Project | Phase | Hours |", "| --- | --- | --- | ---: |")
		for _, entry := range info.Entries {
			lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s |", strOr(entry.Date, "?"), entry.ClientProject, entry.Phase, fmtHours(entry.Hours)))
		}
	} else {
		lines = append(lines, "No entries.")
	}
	return strings.Join(lines, "\n")
}

func formatOpenWeeksList(info TimesheetInfo) string {
	if len(info.OpenWeeks) == 0 {
		return "No open timesheets were found on the list."
	}
	lines := []string{}
	for _, week := range info.OpenWeeks {
		lines = append(lines, fmt.Sprintf("- %s → %s · %s · %s · id %s", week.Start, week.End, week.Title, fmtHours(week.Hours), week.TimesheetID))
	}
	return strings.Join(lines, "\n")
}

func listPageMessage(info TimesheetInfo) string {
	if len(info.OpenWeeks) == 0 {
		return "The open tab is the timesheets list, not a weekly grid, and no open timesheets were found on it. Switch the list to its Open tab or open a weekly timesheet directly."
	}
	return "The open tab is the timesheets list, not a weekly grid. Open one of these timesheets:\n" + formatOpenWeeksList(info)
}

func bridgeRead(client *BridgeDaemonClient) (TimesheetInfo, error) {
	var info TimesheetInfo
	err := client.Request("read", map[string]any{}, 120000, &info)
	return info, err
}

type bridgeFillEntry struct {
	Date          string  `json:"date"`
	ClientProject string  `json:"clientProject"`
	Phase         string  `json:"phase"`
	Hours         float64 `json:"hours"`
	JiraID        string  `json:"jiraId"`
	Notes         string  `json:"notes"`
}

func toBridgeEntries(entries []PlannedEntry) []bridgeFillEntry {
	out := []bridgeFillEntry{}
	for _, e := range entries {
		if e.Status != "ready" || e.Hours == nil || e.ClientProject == nil || e.Phase == nil {
			continue
		}
		out = append(out, bridgeFillEntry{
			Date: e.Date, ClientProject: *e.ClientProject, Phase: *e.Phase, Hours: *e.Hours,
			JiraID: strOr(e.JiraID, e.Label), Notes: e.Notes,
		})
	}
	return out
}

type bridgeFillResult struct {
	ClearedRows  int      `json:"clearedRows"`
	Filled       int      `json:"filled"`
	Skipped      int      `json:"skipped"`
	Rows         int      `json:"rows"`
	RemovedRows  int      `json:"removedRows"`
	Conflicts    []string `json:"conflicts"`
	Verification []string `json:"verification"`
	TotalHours   float64  `json:"totalHours"`
	URL          string   `json:"url"`
}

func historyWeekBoundary(raw string) (string, error) {
	parsed, err := parseWeekArg(raw)
	if err != nil {
		return "", err
	}
	return startOfSiteWeek(parsed, mcpConfig.WeekStartsOn), nil
}

func argString(args map[string]json.RawMessage, key string) string {
	raw, ok := args[key]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func argStringPtr(args map[string]json.RawMessage, key string) *string {
	raw, ok := args[key]
	if !ok || string(raw) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil
	}
	return &s
}

func argBool(args map[string]json.RawMessage, key string) bool {
	raw, ok := args[key]
	if !ok {
		return false
	}
	var b bool
	_ = json.Unmarshal(raw, &b)
	return b
}

func argIntPtr(args map[string]json.RawMessage, key string) *int {
	raw, ok := args[key]
	if !ok || string(raw) == "null" {
		return nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		f, ferr := strconv.ParseFloat(string(raw), 64)
		if ferr != nil {
			return nil
		}
		n = int(f)
	}
	return &n
}

func argEntries(args map[string]json.RawMessage) ([]TimeEntryInput, error) {
	raw, ok := args["entries"]
	if !ok || string(raw) == "null" {
		return nil, nil
	}
	return normalizeTimeEntriesJSON(raw)
}

func objectSchema(props map[string]any, required []string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func strProp(desc string) map[string]any {
	m := map[string]any{"type": "string"}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func entriesProp(desc string) map[string]any {
	item := objectSchema(map[string]any{
		"date":          strProp("Entry date in YYYY-MM-DD form."),
		"label":         strProp("Jira key (e.g. ACME-1904) or a free-form alias such as 'Internal - training'."),
		"hours":         map[string]any{"type": "number", "exclusiveMinimum": 0, "maximum": 24},
		"jiraId":        strProp("Value for the JIRA ID field. Defaults to the label/mapping."),
		"clientProject": strProp("Exact Client : Project, if already resolved. Takes precedence over mappings."),
		"phase":         strProp("Exact phase, if already resolved. Takes precedence over mappings."),
		"description":   strProp(""),
		"notes":         strProp(""),
		"done":          map[string]any{"type": "boolean", "description": "Defaults to true for explicitly supplied entries."},
	}, []string{"date", "label", "hours"})
	return map[string]any{"type": "array", "items": item, "description": desc}
}

type mcpTool struct {
	Name        string
	Title       string
	Description string
	Schema      map[string]any
	Handler     func(args map[string]json.RawMessage) toolResult
}

func mcpTools() []mcpTool {
	weekProp := strProp("Any date in the week (YYYY-MM-DD or DD.MM.YYYY).")
	return []mcpTool{
		{
			Name: "timesheet_bridge_status", Title: "Bridge status",
			Description: "Check whether the local browser extension is connected. Returns the port and token to paste into the extension popup.",
			Schema:      objectSchema(map[string]any{}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				return ok(describeBridge())
			},
		},
		{
			Name: "timesheet_status", Title: "Timesheet status",
			Description: "Read the current weekly timesheet through the browser bridge: status, total, and entries. Read-only.",
			Schema: objectSchema(map[string]any{
				"week": strProp("Any date in the week (YYYY-MM-DD or DD.MM.YYYY). Defaults to the week open in the browser."),
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				info, err := bridgeRead(bridge)
				if err != nil {
					return errResult(err)
				}
				if !info.Found {
					if info.PageKind == "list" {
						return fail(listPageMessage(info))
					}
					return fail("The bridge is connected, but the open tab is not the weekly timesheet grid.")
				}
				weekArg := argString(args, "week")
				var weekStart string
				requested := ""
				if weekArg != "" {
					parsed, err := parseWeekArg(weekArg)
					if err != nil {
						return errResult(err)
					}
					requested = parsed
					weekStart = startOfSiteWeek(parsed, mcpConfig.WeekStartsOn)
				} else if info.PeriodStart != nil {
					weekStart = *info.PeriodStart
				} else {
					weekStart = startOfSiteWeek(todayISO(), mcpConfig.WeekStartsOn)
				}
				if info.PeriodStart == nil || (requested != "" && !isWithinWeek(requested, *info.PeriodStart)) || (requested == "" && *info.PeriodStart != weekStart) {
					return fail(fmt.Sprintf("The open timesheet is %s to %s, but the requested week starts %s. Open the correct week in the browser first.",
						strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart))
				}
				return ok(formatTimesheet(info))
			},
		},
		{
			Name: "timesheet_preview", Title: "Preview timesheet",
			Description: "Take timesheet entries (passed directly as `entries`, or from the optional configured JSON entries file), map labels to project/phase/JIRA ID, compare with the open timesheet, and show exactly what would be filled. Read-only; no writes. " + historySearchGuidance,
			Schema: objectSchema(map[string]any{
				"entries":           entriesProp("Entries to preview. Preferred, file-less path; falls back to the configured JSON entries file when omitted."),
				"week":              weekProp,
				"includeIncomplete": map[string]any{"type": "boolean", "description": "Include entries not marked done and entries without hours. Explicit entries are done by default."},
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				direct, err := argEntries(args)
				if err != nil {
					return errResult(err)
				}
				allEntries, err := loadToolEntries(direct)
				if err != nil {
					return errResult(err)
				}
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				weekStart, err := resolveEntriesWeek(allEntries, argString(args, "week"))
				if err != nil {
					return errResult(err)
				}
				var timesheet *TimesheetInfo
				bridgeNote := ""
				// On-demand: preview is a bridge call, so it may spawn the
				// daemon or replace one running an older version.
				if daemonClient, derr := ensureCurrentBridgeClient(mcpConfig); derr != nil {
					bridgeNote = derr.Error()
				} else {
					mcpBridge = daemonClient
					info, err := bridgeRead(daemonClient)
					if err != nil {
						bridgeNote = err.Error()
					} else if info.PageKind == "list" {
						bridgeNote = listPageMessage(info)
					} else if info.PeriodStart != nil && isWithinWeek(requestedWeekDate(argString(args, "week"), allEntries), *info.PeriodStart) {
						timesheet = &info
					} else {
						bridgeNote = fmt.Sprintf("The open tab is %s to %s, not %s. Open the requested week for a diff.", strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart)
					}
				}
				preview := BuildPreviewFromEntries(allEntries, mappings, PreviewOptions{
					WeekStart: weekStart, RequireDone: !argBool(args, "includeIncomplete"), Timesheet: timesheet, WeekStartsOn: mcpConfig.WeekStartsOn,
				})
				text := FormatPreviewTable(preview)
				if bridgeNote != "" {
					text += "\n\n_" + bridgeNote + "_"
				}
				return ok(text)
			},
		},
		{
			Name: "timesheet_projects", Title: "Project picker options",
			Description: "Read project options from the open SuiteProjects timesheet. Without query, lists the preloaded Client : Project options in the timesheet row dropdown (a fast subset). With query, searches the full project catalog through the picker's search popup, so it also finds projects that are not among the preloaded options. Read-only.",
			Schema: objectSchema(map[string]any{
				"query": strProp("Search text for the full project catalog, e.g. 'dfs' or a project label. Omit to list the preloaded timesheet options."),
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				query := argString(args, "query")
				payload := map[string]any{}
				if query != "" {
					payload["query"] = query
				}
				var data struct {
					Query      *string  `json:"query"`
					Projects   []string `json:"projects"`
					Source     string   `json:"source"`
					Searchable bool     `json:"searchable"`
				}
				if err := bridge.Request("projects", payload, 120000, &data); err != nil {
					return errResult(err)
				}
				if len(data.Projects) == 0 {
					if query != "" {
						return ok(fmt.Sprintf("No projects found for %q. Try a shorter or more distinctive search term.", query))
					}
					return ok("No project options were found in the open timesheet.")
				}
				lines := []string{}
				if query != "" {
					lines = append(lines, fmt.Sprintf("Projects matching %q (%d):", query, len(data.Projects)))
				} else {
					lines = append(lines, fmt.Sprintf("Preloaded project options (%d). Pass query to search the full picker catalog:", len(data.Projects)))
				}
				for _, p := range data.Projects {
					lines = append(lines, "- "+p)
				}
				return ok(strings.Join(lines, "\n"))
			},
		},
		{
			Name: "timesheet_phases", Title: "Project phases",
			Description: "List the exact phase options for a Client : Project using the open SuiteProjects timesheet. Works for projects found through the search popup as well as preloaded ones. Read-only; an empty row may be used briefly and reset, nothing is saved.",
			Schema: objectSchema(map[string]any{
				"project": strProp("Exact Client : Project option, e.g. 'Acme : Acme - Platform 2026'."),
			}, []string{"project"}),
			Handler: func(args map[string]json.RawMessage) toolResult {
				project := argString(args, "project")
				if project == "" {
					return fail("project is required")
				}
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				var data struct {
					Project *string  `json:"project"`
					Phases  []string `json:"phases"`
				}
				if err := bridge.Request("phases", map[string]any{"project": project}, 120000, &data); err != nil {
					return errResult(err)
				}
				if len(data.Phases) == 0 {
					return ok(fmt.Sprintf("No phase options found for %s.", project))
				}
				name := project
				if data.Project != nil {
					name = *data.Project
				}
				lines := []string{fmt.Sprintf("Phases for %s:", name)}
				for _, ph := range data.Phases {
					lines = append(lines, "- "+ph)
				}
				return ok(strings.Join(lines, "\n"))
			},
		},
		{
			Name: "timesheet_history", Title: "Timesheet history",
			Description: "List saved timesheets from SuiteProjects Pro (submitted, approved, rejected, archived, open, or all) with period, status, total hours, and timesheet ID. Read-only; works through a temporary browser tab and leaves the open draft untouched.",
			Schema: objectSchema(map[string]any{
				"from":   strProp("Include timesheets starting on/after this date (any date in the week, YYYY-MM-DD or DD.MM.YYYY)."),
				"to":     strProp("Include timesheets starting on/before this date (any date in the week, YYYY-MM-DD or DD.MM.YYYY)."),
				"limit":  map[string]any{"type": "integer", "exclusiveMinimum": 0, "description": "Maximum number of rows to return. Default 12 recent rows, or 100 with a date range."},
				"status": map[string]any{"type": "string", "enum": []string{"all", "submitted", "approved", "open", "to_approve", "rejected", "archived"}, "description": "Timesheet status tab to read. Default all."},
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				payload := map[string]any{"limit": nil, "status": strOr(argStringPtr(args, "status"), "all")}
				if v := argString(args, "from"); v != "" {
					parsed, err := parseWeekArg(v)
					if err != nil {
						return errResult(err)
					}
					payload["from"] = parsed
				} else {
					payload["from"] = nil
				}
				if v := argString(args, "to"); v != "" {
					parsed, err := parseWeekArg(v)
					if err != nil {
						return errResult(err)
					}
					payload["to"] = parsed
				} else {
					payload["to"] = nil
				}
				if limit := argIntPtr(args, "limit"); limit != nil {
					payload["limit"] = *limit
				}
				var data HistoryListResult
				if err := bridge.Request("historyList", payload, 120000, &data); err != nil {
					return errResult(err)
				}
				return ok(FormatHistoryList(data))
			},
		},
		{
			Name: "timesheet_read", Title: "Read a saved timesheet",
			Description: "Read one saved timesheet report for the week containing the given date: status, total hours, and time entries with Client : Project, phase, JIRA ID, notes, and hours. Read-only; opens and closes a temporary browser tab.",
			Schema: objectSchema(map[string]any{
				"week": strProp("Any date in the week (YYYY-MM-DD or DD.MM.YYYY)."),
			}, []string{"week"}),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				parsed, err := parseWeekArg(argString(args, "week"))
				if err != nil {
					return errResult(err)
				}
				weekStart := startOfSiteWeek(parsed, mcpConfig.WeekStartsOn)
				var report SavedReport
				if err := bridge.Request("historyRead", map[string]any{"week": weekStart, "within": parsed}, 120000, &report); err != nil {
					return errResult(err)
				}
				return ok(FormatSavedReport(report))
			},
		},
		{
			Name: "timesheet_audit", Title: "Audit entries against saved timesheet",
			Description: "Compare entries (passed directly as `entries`, or from the optional configured JSON entries file) with the saved SuiteProjects timesheet for one week (or a date range of weeks): day totals, missing/extra entries, hours differences, and notes differences. Read-only.",
			Schema: objectSchema(map[string]any{
				"entries": entriesProp("Entries to audit. Preferred, file-less path; falls back to the configured JSON entries file when omitted."),
				"week":    strProp("Audit one week containing this date (YYYY-MM-DD or DD.MM.YYYY)."),
				"from":    strProp("Start date of a week range to audit (requires to)."),
				"to":      strProp("End date of a week range to audit (requires from)."),
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				direct, err := argEntries(args)
				if err != nil {
					return errResult(err)
				}
				allEntries, err := loadToolEntries(direct)
				if err != nil {
					return errResult(err)
				}
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				auditOne := func(report SavedReport, reportWeek string) AuditResult {
					if report.PeriodStart != nil && *report.PeriodStart != "" {
						reportWeek = *report.PeriodStart
					}
					return AuditEntries(allEntries, mappings, report, reportWeek)
				}
				if week := argString(args, "week"); week != "" {
					weekStart, err := resolveEntriesWeek(allEntries, week)
					if err != nil {
						return errResult(err)
					}
					within, err := parseWeekArg(week)
					if err != nil {
						return errResult(err)
					}
					var report SavedReport
					if err := bridge.Request("historyRead", map[string]any{"week": weekStart, "within": within}, 120000, &report); err != nil {
						return errResult(err)
					}
					return ok(FormatAuditResult(auditOne(report, weekStart), &report))
				}
				fromRaw, toRaw := argString(args, "from"), argString(args, "to")
				if fromRaw == "" || toRaw == "" {
					return fail("Pass week, or both from and to for a range.")
				}
				fromStart, err := historyWeekBoundary(fromRaw)
				if err != nil {
					return errResult(err)
				}
				toStart, err := historyWeekBoundary(toRaw)
				if err != nil {
					return errResult(err)
				}
				if fromStart > toStart {
					return fail("from must be on or before to.")
				}
				weeks := []string{}
				for current := fromStart; current <= toStart && len(weeks) < 52; current = addDays(current, 7) {
					weeks = append(weeks, current)
				}
				var data struct {
					Reports []struct {
						Week   string       `json:"week"`
						Report *SavedReport `json:"report"`
						Error  *string      `json:"error"`
					} `json:"reports"`
				}
				if err := bridge.Request("historyReadMany", map[string]any{"weeks": weeks}, 600000, &data); err != nil {
					return errResult(err)
				}
				blocks := []string{}
				for _, item := range data.Reports {
					if item.Report == nil {
						blocks = append(blocks, fmt.Sprintf("Audit week %s - %s: %s", formatDay(item.Week), formatDay(addDays(item.Week, 6)), strOr(item.Error, "saved timesheet not found.")))
						continue
					}
					blocks = append(blocks, FormatAuditResult(auditOne(*item.Report, item.Week), item.Report))
				}
				if len(blocks) == 0 {
					return ok("No weeks found in the requested range.")
				}
				return ok(strings.Join(blocks, "\n\n---\n\n"))
			},
		},
		{
			Name: "timesheet_search", Title: "Search saved timesheets",
			Description: "Search entries across saved SuiteProjects timesheets for a text query in project, phase, JIRA ID, description, or notes (for example an alias or project name). Read-only; opens and closes a temporary browser tab. " +
				"Use this when you are unsure how a label was booked before — but ask the user first whether you should search their history, then confirm any candidate mapping with them before applying or saving it.",
			Schema: objectSchema(map[string]any{
				"query": strProp("Text to find in saved time entries."),
				"from":  strProp("Only scan timesheets whose week overlaps this date range (from)."),
				"to":    strProp("Only scan timesheets whose week overlaps this date range (to)."),
				"limit": map[string]any{"type": "integer", "exclusiveMinimum": 0, "description": "Maximum number of saved timesheets to scan. Default 12 recent, or 52 with a date range."},
			}, []string{"query"}),
			Handler: func(args map[string]json.RawMessage) toolResult {
				query := argString(args, "query")
				if query == "" {
					return fail("query is required")
				}
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				payload := map[string]any{"query": query, "from": nil, "to": nil, "limit": nil}
				if v := argString(args, "from"); v != "" {
					parsed, err := parseWeekArg(v)
					if err != nil {
						return errResult(err)
					}
					payload["from"] = parsed
				}
				if v := argString(args, "to"); v != "" {
					parsed, err := parseWeekArg(v)
					if err != nil {
						return errResult(err)
					}
					payload["to"] = parsed
				}
				if limit := argIntPtr(args, "limit"); limit != nil {
					payload["limit"] = *limit
				}
				var data HistorySearchResult
				if err := bridge.Request("historySearch", payload, 600000, &data); err != nil {
					return errResult(err)
				}
				return ok(FormatHistorySearch(data))
			},
		},
		{
			Name: "timesheet_fill", Title: "Fill timesheet draft",
			Description: "Rebuild the weekly grid in the open browser tab: clear the existing rows, add the supplied entries, and leave the draft unsaved for review. It never clicks Save or Save & Submit; the user reviews the highlighted cells and submits on the website. " + historySearchGuidance,
			Schema: objectSchema(map[string]any{
				"entries":           entriesProp("Entries to fill. Preferred, file-less path; falls back to the configured JSON entries file when omitted."),
				"week":              weekProp,
				"overwrite":         map[string]any{"type": "boolean", "description": "Replace existing cell values instead of reporting a conflict."},
				"force":             map[string]any{"type": "boolean", "description": "Fill only the ready entries even if some entries are unmapped or have no hours."},
				"includeIncomplete": map[string]any{"type": "boolean", "description": "Include entries not marked done. Explicit entries are done by default."},
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				bridge, err := requireBridge()
				if err != nil {
					return errResult(err)
				}
				direct, err := argEntries(args)
				if err != nil {
					return errResult(err)
				}
				allEntries, err := loadToolEntries(direct)
				if err != nil {
					return errResult(err)
				}
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				weekStart, err := resolveEntriesWeek(allEntries, argString(args, "week"))
				if err != nil {
					return errResult(err)
				}
				info, err := bridgeRead(bridge)
				if err != nil {
					return errResult(err)
				}
				if !info.Found {
					if info.PageKind == "list" {
						return fail(listPageMessage(info))
					}
					return fail("The open browser tab is not the weekly timesheet grid. Open the timesheet first.")
				}
				if info.PeriodStart == nil || !isWithinWeek(requestedWeekDate(argString(args, "week"), allEntries), *info.PeriodStart) {
					return fail(fmt.Sprintf("The open timesheet is %s to %s, but the requested week starts %s. Open the correct week in the browser first.",
						strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart))
				}
				weekStart = *info.PeriodStart
				if !strings.EqualFold(strOr(info.Status, ""), "open") {
					return fail(fmt.Sprintf("The timesheet is %s; only Open timesheets can be filled.", strOr(info.Status, "?")))
				}
				preview := BuildPreviewFromEntries(allEntries, mappings, PreviewOptions{
					WeekStart: weekStart, RequireDone: !argBool(args, "includeIncomplete"), Timesheet: &info, WeekStartsOn: mcpConfig.WeekStartsOn,
				})
				blocked := 0
				for _, e := range preview.Entries {
					if e.Status == "unmapped" || e.Status == "missing-hours" {
						blocked++
					}
				}
				if blocked > 0 && !argBool(args, "force") {
					noun := "are"
					if blocked == 1 {
						noun = "is"
					}
					return fail(fmt.Sprintf("%s\n\n%d entr%s %s not ready. Fix the entries or mappings, ask the user whether you should search their timesheet history for how similar labels were booked before, or pass force=true to fill only the ready entries.",
						FormatPreviewTable(preview), blocked, pluralSuffix(blocked), noun))
				}
				var result bridgeFillResult
				payload := map[string]any{
					"weekStart": weekStart,
					"entries":   toBridgeEntries(preview.Entries),
					"overwrite": argBool(args, "overwrite"),
				}
				if err := bridge.Request("fill", payload, 120000, &result); err != nil {
					return errResult(err)
				}
				lines := []string{
					fmt.Sprintf("Cleared %d existing row(s); filled %d cell(s) across %d ticket row(s); removed %d empty row(s). **Nothing has been saved.**", result.ClearedRows, result.Filled, result.Rows, result.RemovedRows),
					fmt.Sprintf("Skipped: %d · Total now: %s", result.Skipped, fmtHours(result.TotalHours)),
				}
				if len(result.Conflicts) > 0 {
					lines = append(lines, "", "Conflicts:")
					for _, c := range result.Conflicts {
						lines = append(lines, "- "+c)
					}
				}
				if len(result.Verification) > 0 {
					lines = append(lines, "", "Verification warnings:")
					for _, v := range result.Verification {
						lines = append(lines, "- "+v)
					}
				}
				lines = append(lines, "", "Review the highlighted cells in the browser. If they look right, click **Save & Submit** yourself. This MCP has no submit capability.")
				return ok(strings.Join(lines, "\n"))
			},
		},
		{
			Name: "timesheet_map", Title: "Map an entry label",
			Description: "Add or replace a mapping from an entry label (Jira key or alias) to an exact Client : Project and Phase.",
			Schema: objectSchema(map[string]any{
				"label":         strProp("Jira key such as ACME-1904, or a free-form alias such as 'Internal - K8s course'."),
				"clientProject": strProp("Exact SuiteProjects Pro option, e.g. 'Acme : Acme - Platform 2026'."),
				"phase":         strProp("Exact phase option, e.g. 'Platform Engineer'."),
				"jiraId":        strProp("Value for the time entry's JIRA ID field. Defaults to the label."),
				"notes":         strProp(""),
			}, []string{"label", "clientProject", "phase"}),
			Handler: func(args map[string]json.RawMessage) toolResult {
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				label := argString(args, "label")
				jiraID := argString(args, "jiraId")
				if jiraID == "" && LooksLikeJiraKey(label) {
					jiraID = label
				}
				next := UpsertMapping(mappings, Mapping{
					Label:         label,
					ClientProject: argString(args, "clientProject"),
					Phase:         argString(args, "phase"),
					JiraID:        jiraID,
					Notes:         argString(args, "notes"),
				})
				if err := SaveMappings(mcpConfig.MappingsPath, next); err != nil {
					return errResult(err)
				}
				return ok(fmt.Sprintf("Saved mapping for %s → %s / %s.", label, argString(args, "clientProject"), argString(args, "phase")))
			},
		},
		{
			Name: "timesheet_mappings", Title: "List mappings",
			Description: "List the local label → Client : Project / Phase / JIRA ID / Notes mappings. Read-only.",
			Schema: objectSchema(map[string]any{
				"json": map[string]any{"type": "boolean", "description": "Return the raw JSON mapping file instead of a table."},
			}, nil),
			Handler: func(args map[string]json.RawMessage) toolResult {
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				if argBool(args, "json") {
					data, _ := json.MarshalIndent(mappings, "", "  ")
					return ok(string(data))
				}
				lines := []string{"| Label | Project / Phase | JIRA ID | Notes |", "| --- | --- | --- | --- |"}
				for _, m := range mappings.Mappings {
					lines = append(lines, fmt.Sprintf("| %s | %s / %s | %s | %s |",
						previewCell(m.Label), previewCell(m.ClientProject), previewCell(m.Phase), previewCell(m.JiraID), previewCell(m.Notes)))
				}
				return ok(strings.Join(lines, "\n"))
			},
		},
		{
			Name: "timesheet_unmap", Title: "Remove a mapping",
			Description: "Remove a local label mapping. Requires confirm=true. It does not touch SuiteProjects Pro projects or phases.",
			Schema: objectSchema(map[string]any{
				"label":   strProp(""),
				"confirm": map[string]any{"type": "boolean", "description": "Must be true to remove the mapping."},
			}, []string{"label", "confirm"}),
			Handler: func(args map[string]json.RawMessage) toolResult {
				if !argBool(args, "confirm") {
					return fail("Refusing to remove a mapping without confirm=true.")
				}
				mappings, err := LoadMappings(mcpConfig.MappingsPath)
				if err != nil {
					return errResult(err)
				}
				label := argString(args, "label")
				next, removed := RemoveMapping(mappings, label)
				if err := SaveMappings(mcpConfig.MappingsPath, next); err != nil {
					return errResult(err)
				}
				if removed > 0 {
					return ok(fmt.Sprintf("Removed %d mapping(s) for %s.", removed, label))
				}
				return ok(fmt.Sprintf("No mapping found for %s.", label))
			},
		},
	}
}

func pluralSuffix(n int) string {
	if n == 1 {
		return "y is"
	}
	return "ies are"
}

// --- MCP stdio protocol ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func runMCPServer() error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	mcpConfig = config
	initLogger(config)
	// A restarted client may run a newer binary than the one that last
	// extracted the browser extension. Refresh the folder on disk here so
	// the popup can tell the user to reload; a refresh failure must not
	// stop the server from starting.
	if updated, err := ensureExtensionUpToDate(config); err != nil {
		logMsg(fmt.Sprintf("Extension refresh failed: %v", err))
	} else if updated {
		logMsg("Extension files updated on disk; reload the extension in the browser to apply.")
	}
	// The bridge daemon is spawned lazily by the first bridge tool call and
	// exits after an idle timeout — nothing runs in the background just
	// because a client connected this server.
	logMsg("MCP server connected")

	tools := mcpTools()
	byName := map[string]mcpTool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()

	write := func(payload any) {
		data, _ := json.Marshal(payload)
		_, _ = out.Write(data)
		_ = out.WriteByte('\n')
		_ = out.Flush()
	}
	respond := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
	}
	respondError := func(id json.RawMessage, code int, message string) {
		write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "error": map[string]any{"code": code, "message": message}})
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		isNotification := len(req.ID) == 0 || string(req.ID) == "null"
		switch req.Method {
		case "initialize":
			protocolVersion := "2025-03-26"
			if len(req.Params) > 0 {
				var params struct {
					ProtocolVersion string `json:"protocolVersion"`
				}
				_ = json.Unmarshal(req.Params, &params)
				if params.ProtocolVersion != "" {
					protocolVersion = params.ProtocolVersion
				}
			}
			if !isNotification {
				respond(req.ID, map[string]any{
					"protocolVersion": protocolVersion,
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "suiteprojects-timesheets", "version": serverVersion},
					"instructions":    mcpInstructions,
				})
			}
		case "ping":
			if !isNotification {
				respond(req.ID, map[string]any{})
			}
		case "tools/list":
			list := []any{}
			for _, tool := range tools {
				list = append(list, map[string]any{
					"name": tool.Name, "title": tool.Title, "description": tool.Description, "inputSchema": tool.Schema,
				})
			}
			if !isNotification {
				respond(req.ID, map[string]any{"tools": list})
			}
		case "tools/call":
			var params struct {
				Name      string                     `json:"name"`
				Arguments map[string]json.RawMessage `json:"arguments"`
			}
			if len(req.Params) > 0 {
				_ = json.Unmarshal(req.Params, &params)
			}
			tool, found := byName[params.Name]
			if !found {
				if !isNotification {
					respondError(req.ID, -32602, "unknown tool: "+params.Name)
				}
				continue
			}
			if params.Arguments == nil {
				params.Arguments = map[string]json.RawMessage{}
			}
			result := tool.Handler(params.Arguments)
			content := []any{map[string]any{"type": "text", "text": result.Text}}
			payload := map[string]any{"content": content}
			if result.IsError {
				payload["isError"] = true
			}
			if !isNotification {
				respond(req.ID, payload)
			}
		default:
			if strings.HasPrefix(req.Method, "notifications/") {
				continue
			}
			if !isNotification {
				respondError(req.ID, -32601, "method not found: "+req.Method)
			}
		}
	}
	return scanner.Err()
}
