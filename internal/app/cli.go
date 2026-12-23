package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	extensionfs "github.com/psampir/suiteprojects-timesheets-mcp/internal/extension"
)

type flags map[string]any

func parseFlags(argv []string) flags {
	out := flags{}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if !strings.HasPrefix(arg, "--") {
			continue
		}
		body := arg[2:]
		if eq := strings.IndexByte(body, '='); eq >= 0 {
			out[body[:eq]] = body[eq+1:]
			continue
		}
		if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--") {
			out[body] = argv[i+1]
			i++
		} else {
			out[body] = true
		}
	}
	return out
}

func flagStr(f flags, key string) string {
	if v, ok := f[key].(string); ok {
		return v
	}
	return ""
}

func flagBool(f flags, key string) bool {
	switch v := f[key].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	}
	return false
}

func readStdin() (string, error) {
	data, err := io.ReadAll(os.Stdin)
	return string(data), err
}

// LoadCliEntries resolves entries in priority order: --stdin,
// --entries-file, then the configured JSON entries file.
func LoadCliEntries(config *AppConfig, f flags) ([]TimeEntryInput, error) {
	if flagBool(f, "stdin") {
		text, err := readStdin()
		if err != nil {
			return nil, err
		}
		var parsed any
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return nil, err
		}
		return NormalizeTimeEntries(parsed)
	}
	if entriesFile := flagStr(f, "entries-file"); entriesFile != "" {
		data, err := os.ReadFile(entriesFile)
		if err != nil {
			return nil, err
		}
		var parsed any
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, err
		}
		return NormalizeTimeEntries(parsed)
	}
	loaded, err := LoadSource(config)
	if err != nil {
		return nil, err
	}
	if loaded.Kind == "none" {
		return nil, fmt.Errorf("no entries supplied and no JSON entries file configured. Pass --stdin or --entries-file <path.json>, " +
			"or run `setup` to optionally configure a JSON entries file")
	}
	return loaded.Entries, nil
}

func resolveCliWeek(entries []TimeEntryInput, f flags, config *AppConfig) (string, error) {
	return ResolveWeekStartFromEntries(entries, flagStr(f, "week"), config.WeekStartsOn)
}

func cliPreviewFor(entries []TimeEntryInput, config *AppConfig, options PreviewOptions) (PreviewResult, error) {
	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		return PreviewResult{}, err
	}
	options.WeekStartsOn = config.WeekStartsOn
	return BuildPreviewFromEntries(entries, mappings, options), nil
}

func withBridge(waitMs int, fn func(client *BridgeDaemonClient) error) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	// Same funnel as the MCP bridge tools: spawn if absent, replace if
	// older, keep a daemon at this version or newer. Doctor stays on
	// EnsureDaemon so the diagnostic command does not replace a daemon.
	client, err := ensureCurrentBridgeClient(config)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(time.Duration(waitMs) * time.Millisecond)
	for {
		status, err := client.Status()
		if err != nil {
			return err
		}
		if status.Connected {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the browser bridge is not connected. Port %d, token %s. Load the extension (see `setup`), open the weekly timesheet, and paste the port/token into the popup. %s",
				status.Port, status.Token, strVal(status.LastError))
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fn(client)
}

func formatTimesheetCLI(info TimesheetInfo) string { return formatTimesheet(info) }

func cmdBridge(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	bridge := NewBridgeServer(config)
	if err := bridge.Start(); err != nil {
		return err
	}
	defer func() { _ = bridge.Stop() }()
	fmt.Printf("Bridge listening on 127.0.0.1:%d\n", bridge.Port)
	fmt.Printf("Token: %s\n", bridge.Token)
	fmt.Printf("WebSocket URL: %s\n", bridge.wsURL())
	fmt.Println("Load the extension (see `setup`), open the weekly timesheet, and paste the port/token into the popup.")
	if flagBool(f, "wait") {
		timeoutSeconds := 300
		if v := flagStr(f, "timeout"); v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				timeoutSeconds = n
			}
		}
		deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
		for !bridge.Status().Connected {
			if time.Now().After(deadline) {
				return fmt.Errorf("the browser bridge is not connected. Port %d, token %s. Load the extension, open the timesheet, and paste the port/token into the popup", bridge.Port, bridge.Token)
			}
			time.Sleep(500 * time.Millisecond)
		}
		fmt.Println("Extension connected.")
		if flagBool(f, "probe") {
			pingData, err := bridge.Request("ping", map[string]any{}, 120*time.Second)
			if err != nil {
				return err
			}
			fmt.Printf("ping: %s\n", indentJSON(pingData))
			readData, err := bridge.Request("read", map[string]any{}, 120*time.Second)
			if err != nil {
				return err
			}
			fmt.Printf("read: %s\n", indentJSON(readData))
		}
	}
	fmt.Println("Bridge is running. Press Ctrl+C to stop.")
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	<-signals
	return bridge.Stop()
}

func indentJSON(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(data)
}

func cmdStatus(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	rawWeek := flagStr(f, "week")
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		info, err := bridgeRead(client)
		if err != nil {
			return err
		}
		if !info.Found {
			if info.PageKind == "list" {
				return fmt.Errorf("%s", listPageMessage(info))
			}
			return fmt.Errorf("the open tab is not the weekly timesheet grid")
		}
		weekStart := ""
		requested := ""
		if rawWeek != "" {
			parsed, err := parseWeekArg(rawWeek)
			if err != nil {
				return err
			}
			requested = parsed
			weekStart = startOfSiteWeek(parsed, config.WeekStartsOn)
		} else if info.PeriodStart != nil {
			weekStart = *info.PeriodStart
		} else {
			weekStart = startOfSiteWeek(todayISO(), config.WeekStartsOn)
		}
		if info.PeriodStart == nil || (requested != "" && !isWithinWeek(requested, *info.PeriodStart)) || (requested == "" && *info.PeriodStart != weekStart) {
			return fmt.Errorf("the open timesheet is %s to %s, but the requested week starts %s. Open the correct week in the browser first",
				strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart)
		}
		fmt.Println(formatTimesheetCLI(info))
		return nil
	})
}

func cmdProjects(f flags) error {
	query := flagStr(f, "query")
	if query == "" {
		query = flagStr(f, "search")
	}
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		payload := map[string]any{}
		if query != "" {
			payload["query"] = query
		}
		var raw json.RawMessage
		if err := client.Request("projects", payload, 120000, &raw); err != nil {
			return err
		}
		fmt.Println(indentJSON(raw))
		return nil
	})
}

func cmdPreview(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	allEntries, err := LoadCliEntries(config, f)
	if err != nil {
		return err
	}
	weekStart, err := resolveCliWeek(allEntries, f, config)
	if err != nil {
		return err
	}
	requireDone := !flagBool(f, "include-incomplete")

	if flagBool(f, "no-bridge") {
		preview, err := cliPreviewFor(allEntries, config, PreviewOptions{WeekStart: weekStart, RequireDone: requireDone})
		if err != nil {
			return err
		}
		fmt.Println(FormatPreviewTable(preview))
		return nil
	}

	var timesheet *TimesheetInfo
	note := ""
	err = withBridge(10000, func(client *BridgeDaemonClient) error {
		info, err := bridgeRead(client)
		if err != nil {
			return err
		}
		if info.PeriodStart != nil && isWithinWeek(requestedWeekDate(flagStr(f, "week"), allEntries), *info.PeriodStart) {
			timesheet = &info
		} else {
			note = fmt.Sprintf("Open tab is %s to %s, not %s.", strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart)
		}
		return nil
	})
	if err != nil && note == "" {
		note = err.Error()
	}
	preview, err := cliPreviewFor(allEntries, config, PreviewOptions{WeekStart: weekStart, RequireDone: requireDone, Timesheet: timesheet})
	if err != nil {
		return err
	}
	fmt.Println(FormatPreviewTable(preview))
	if note != "" {
		fmt.Printf("\n%s\n", note)
	}
	return nil
}

func cmdFill(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	allEntries, err := LoadCliEntries(config, f)
	if err != nil {
		return err
	}
	weekStart, err := resolveCliWeek(allEntries, f, config)
	if err != nil {
		return err
	}
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		info, err := bridgeRead(client)
		if err != nil {
			return err
		}
		if !info.Found {
			return fmt.Errorf("the open browser tab is not the weekly timesheet grid")
		}
		if info.PeriodStart == nil || !isWithinWeek(requestedWeekDate(flagStr(f, "week"), allEntries), *info.PeriodStart) {
			return fmt.Errorf("the open timesheet is %s to %s, but the requested week starts %s. Open the correct week in the browser first",
				strOr(info.PeriodStart, "?"), strOr(info.PeriodEnd, "?"), weekStart)
		}
		weekStart = *info.PeriodStart
		if !strings.EqualFold(strOr(info.Status, ""), "open") {
			return fmt.Errorf("the timesheet is %s; only Open timesheets can be filled", strOr(info.Status, "?"))
		}
		preview, err := cliPreviewFor(allEntries, config, PreviewOptions{
			WeekStart: weekStart, RequireDone: !flagBool(f, "include-incomplete"), Timesheet: &info,
		})
		if err != nil {
			return err
		}
		blocked := 0
		for _, e := range preview.Entries {
			if e.Status == "unmapped" || e.Status == "missing-hours" {
				blocked++
			}
		}
		if blocked > 0 && !flagBool(f, "force") {
			fmt.Println(FormatPreviewTable(preview))
			return fmt.Errorf("%d entr%s not ready. Fix the entries or mappings, ask the user whether you should search their timesheet history for similar labels, or pass --force to fill only the ready entries", blocked, pluralSuffix(blocked))
		}
		var result bridgeFillResult
		payload := map[string]any{"weekStart": weekStart, "entries": toBridgeEntries(preview.Entries), "overwrite": flagBool(f, "overwrite")}
		if err := client.Request("fill", payload, 120000, &result); err != nil {
			return err
		}
		fmt.Printf("Cleared %d existing row(s); filled %d cell(s) across %d ticket row(s); removed %d empty row(s). Nothing has been saved.\n", result.ClearedRows, result.Filled, result.Rows, result.RemovedRows)
		fmt.Printf("Skipped: %d · Total now: %s\n", result.Skipped, fmtHours(result.TotalHours))
		if len(result.Conflicts) > 0 {
			fmt.Println("\nConflicts:")
			for _, c := range result.Conflicts {
				fmt.Println("- " + c)
			}
		}
		if len(result.Verification) > 0 {
			fmt.Println("\nVerification warnings:")
			for _, v := range result.Verification {
				fmt.Println("- " + v)
			}
		}
		fmt.Println("\nReview the highlighted cells in the browser, then click Save & Submit yourself.")
		return nil
	})
}

func cmdParse(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	allEntries, err := LoadCliEntries(config, f)
	if err != nil {
		return err
	}
	weekStart, err := resolveCliWeek(allEntries, f, config)
	if err != nil {
		return err
	}
	preview, err := cliPreviewFor(allEntries, config, PreviewOptions{
		WeekStart: weekStart, RequireDone: !flagBool(f, "include-incomplete"),
	})
	if err != nil {
		return err
	}
	if flagBool(f, "json") {
		data, _ := json.MarshalIndent(preview, "", "  ")
		fmt.Println(string(data))
	} else {
		fmt.Println(FormatPreviewTable(preview))
	}
	return nil
}

func cmdMap(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	label := flagStr(f, "label")
	clientProject := flagStr(f, "project")
	phase := flagStr(f, "phase")
	if label == "" || clientProject == "" || phase == "" {
		return fmt.Errorf("usage: map --label <label> --project <'Client : Project'> --phase <phase> [--jira-id <id>] [--notes <text>]")
	}
	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		return err
	}
	jiraID := flagStr(f, "jira-id")
	if jiraID == "" && LooksLikeJiraKey(label) {
		jiraID = label
	}
	next := UpsertMapping(mappings, Mapping{Label: label, ClientProject: clientProject, Phase: phase, JiraID: jiraID, Notes: flagStr(f, "notes")})
	if err := SaveMappings(config.MappingsPath, next); err != nil {
		return err
	}
	fmt.Printf("Saved mapping for %s.\n", label)
	return nil
}

func cmdMappings(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		return err
	}
	if flagBool(f, "json") {
		data, _ := json.MarshalIndent(mappings, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	fmt.Println("| Label | Project / Phase | JIRA ID | Notes |")
	fmt.Println("| --- | --- | --- | --- |")
	for _, m := range mappings.Mappings {
		fmt.Printf("| %s | %s / %s | %s | %s |\n", previewCell(m.Label), previewCell(m.ClientProject), previewCell(m.Phase), previewCell(m.JiraID), previewCell(m.Notes))
	}
	return nil
}

func cmdUnmap(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	label := flagStr(f, "label")
	if label == "" {
		return fmt.Errorf("usage: unmap --label <label>")
	}
	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		return err
	}
	next, removed := RemoveMapping(mappings, label)
	if err := SaveMappings(config.MappingsPath, next); err != nil {
		return err
	}
	if removed > 0 {
		fmt.Printf("Removed %d mapping(s) for %s.\n", removed, label)
	} else {
		fmt.Printf("No mapping found for %s.\n", label)
	}
	return nil
}

func parseOptionalLimit(f flags) (*int, error) {
	raw := flagStr(f, "limit")
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("invalid --limit %q", raw)
	}
	return &n, nil
}

func historyRawDate(raw string) *string {
	if raw == "" {
		return nil
	}
	parsed, err := parseWeekArg(raw)
	if err != nil {
		panic(err)
	}
	return &parsed
}

func historyBoundary(raw string, config *AppConfig) *string {
	if raw == "" {
		return nil
	}
	parsed, err := parseWeekArg(raw)
	if err != nil {
		panic(err)
	}
	boundary := startOfSiteWeek(parsed, config.WeekStartsOn)
	return &boundary
}

func cmdHistory(f flags) error {
	_, err := loadConfig(nil)
	if err != nil {
		return err
	}
	status := flagStr(f, "status")
	if status == "" {
		status = "all"
	}
	payload := map[string]any{"status": status}
	if from := historyRawDate(flagStr(f, "from")); from != nil {
		payload["from"] = *from
	} else {
		payload["from"] = nil
	}
	if to := historyRawDate(flagStr(f, "to")); to != nil {
		payload["to"] = *to
	} else {
		payload["to"] = nil
	}
	limit, err := parseOptionalLimit(f)
	if err != nil {
		return err
	}
	if limit != nil {
		payload["limit"] = *limit
	}
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		var data HistoryListResult
		if err := client.Request("historyList", payload, 120000, &data); err != nil {
			return err
		}
		fmt.Println(FormatHistoryList(data))
		return nil
	})
}

func cmdRead(f flags) error {
	week := flagStr(f, "week")
	if week == "" {
		return fmt.Errorf("usage: read --week <date>")
	}
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	parsed, err := parseWeekArg(week)
	if err != nil {
		return err
	}
	weekStart := startOfSiteWeek(parsed, config.WeekStartsOn)
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		var report SavedReport
		if err := client.Request("historyRead", map[string]any{"week": weekStart, "within": parsed}, 120000, &report); err != nil {
			return err
		}
		fmt.Println(FormatSavedReport(report))
		return nil
	})
}

func cmdAudit(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	allEntries, err := LoadCliEntries(config, f)
	if err != nil {
		return err
	}
	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		return err
	}
	auditOne := func(report SavedReport, reportWeek string) AuditResult {
		if report.PeriodStart != nil && *report.PeriodStart != "" {
			reportWeek = *report.PeriodStart
		}
		return AuditEntries(allEntries, mappings, report, reportWeek)
	}
	week := flagStr(f, "week")
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		if week != "" {
			weekStart, err := resolveCliWeek(allEntries, f, config)
			if err != nil {
				return err
			}
			within, err := parseWeekArg(week)
			if err != nil {
				return err
			}
			var report SavedReport
			if err := client.Request("historyRead", map[string]any{"week": weekStart, "within": within}, 120000, &report); err != nil {
				return err
			}
			fmt.Println(FormatAuditResult(auditOne(report, weekStart), &report))
			return nil
		}
		from := historyBoundary(flagStr(f, "from"), config)
		to := historyBoundary(flagStr(f, "to"), config)
		if from == nil || to == nil {
			return fmt.Errorf("usage: audit --week <date> OR audit --from <date> --to <date>")
		}
		if *from > *to {
			return fmt.Errorf("--from must be on or before --to")
		}
		weeks := []string{}
		for current := *from; current <= *to && len(weeks) < 52; current = addDays(current, 7) {
			weeks = append(weeks, current)
		}
		var data struct {
			Reports []struct {
				Week   string       `json:"week"`
				Report *SavedReport `json:"report"`
				Error  *string      `json:"error"`
			} `json:"reports"`
		}
		if err := client.Request("historyReadMany", map[string]any{"weeks": weeks}, 600000, &data); err != nil {
			return err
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
			fmt.Println("No weeks found in the requested range.")
		} else {
			fmt.Println(strings.Join(blocks, "\n\n---\n\n"))
		}
		return nil
	})
}

func cmdSearch(f flags) error {
	query := flagStr(f, "query")
	if query == "" {
		query = flagStr(f, "q")
	}
	if query == "" {
		return fmt.Errorf("usage: search --query <text> [--from <date>] [--to <date>] [--limit <n>]")
	}
	_, err := loadConfig(nil)
	if err != nil {
		return err
	}
	payload := map[string]any{"query": query, "from": nil, "to": nil, "limit": nil}
	if from := historyRawDate(flagStr(f, "from")); from != nil {
		payload["from"] = *from
	}
	if to := historyRawDate(flagStr(f, "to")); to != nil {
		payload["to"] = *to
	}
	limit, err := parseOptionalLimit(f)
	if err != nil {
		return err
	}
	if limit != nil {
		payload["limit"] = *limit
	}
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		var data HistorySearchResult
		if err := client.Request("historySearch", payload, 600000, &data); err != nil {
			return err
		}
		fmt.Println(FormatHistorySearch(data))
		return nil
	})
}

func cmdPhases(f flags) error {
	project := flagStr(f, "project")
	if project == "" {
		return fmt.Errorf("usage: phases --project \"Client : Project\"")
	}
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		var raw json.RawMessage
		if err := client.Request("phases", map[string]any{"project": project}, 120000, &raw); err != nil {
			return err
		}
		fmt.Println(indentJSON(raw))
		return nil
	})
}

func cmdDebug(command string) error {
	return withBridge(30000, func(client *BridgeDaemonClient) error {
		var raw json.RawMessage
		if err := client.Request(command, map[string]any{}, 120000, &raw); err != nil {
			return err
		}
		fmt.Println(indentJSON(raw))
		return nil
	})
}

func normalizeSiteOrigin(input string) (string, error) {
	if strings.TrimSpace(input) == "" {
		return "", nil
	}
	value := strings.TrimSpace(input)
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	// Parse scheme://host manually to avoid importing net/url just for origin.
	schemeEnd := strings.Index(value, "://")
	if schemeEnd < 0 {
		return "", fmt.Errorf("could not parse site origin from %q. Paste the full timesheet URL or host, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com", input)
	}
	scheme := value[:schemeEnd]
	rest := value[schemeEnd+3:]
	host := rest
	for i, r := range rest {
		if r == '/' || r == ':' || r == '?' || r == '#' {
			host = rest[:i]
			break
		}
	}
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("could not parse site origin from %q. Paste the full timesheet URL or host, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com", input)
	}
	if host == "" {
		return "", fmt.Errorf("could not parse site origin from %q. Paste the full timesheet URL or host, e.g. https://your-tenant.app.netsuitesuiteprojectspro.com", input)
	}
	return scheme + "://" + host, nil
}

func executablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "suiteprojects-timesheets"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}

func extractExtensionTo(config *AppConfig) string {
	dest := filepath.Join(config.DataDir, "extension")
	_ = extensionfs.Extract(dest)
	return dest
}

func manifestVersion(data []byte) string {
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ""
	}
	return strings.TrimSpace(manifest.Version)
}

func embeddedExtensionVersion() string {
	data, err := extensionfs.FS.ReadFile("manifest.json")
	if err != nil {
		return ""
	}
	return manifestVersion(data)
}

func diskExtensionVersion(dest string) string {
	data, err := os.ReadFile(filepath.Join(dest, "manifest.json"))
	if err != nil {
		return ""
	}
	return manifestVersion(data)
}

// ensureExtensionUpToDate re-extracts the embedded extension into the data
// dir when the folder there is missing or its manifest version differs from
// the embedded one, then rewrites provision.json so the bridge token and
// ports survive the refresh. It reports whether the folder was updated.
// The folder is removed first so files dropped from newer builds do not
// linger. A folder already at the embedded version is left untouched.
func ensureExtensionUpToDate(config *AppConfig) (bool, error) {
	if config == nil || config.DataDir == "" {
		return false, nil
	}
	dest := filepath.Join(config.DataDir, "extension")
	if embedded := embeddedExtensionVersion(); embedded != "" && diskExtensionVersion(dest) == embedded {
		return false, nil
	}
	if err := os.RemoveAll(dest); err != nil {
		return false, err
	}
	if err := extensionfs.Extract(dest); err != nil {
		return false, err
	}
	if err := writeProvisionFile(dest, config); err != nil {
		return false, err
	}
	return true, nil
}

// writeProvisionFile drops port+token into the extracted extension folder so
// the extension can adopt them at startup without any manual pasting (the
// extension sandbox cannot read the token file itself). Written 0600 next to
// the token file's home; the source tree never contains a provision file.
func writeProvisionFile(extDir string, config *AppConfig) error {
	provision := map[string]any{
		"port":       bridgePort(),
		"daemonPort": daemonPort(),
		"token":      EnsureBridgeToken(config),
	}
	data, err := json.MarshalIndent(provision, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(extDir, "provision.json"), append(data, '\n'), 0o600)
}

func cmdSetup(f flags) error {
	config, err := loadConfig(nil)
	if err != nil {
		return err
	}
	initLogger(config)
	patch := FileConfig{}
	sourceFlag := flagStr(f, "source")
	sourcePathFlag := flagStr(f, "source-path")
	if sourcePathFlag == "" {
		sourcePathFlag = flagStr(f, "note-path") // legacy flag alias
	}
	siteFlag := flagStr(f, "site-origin")
	weekFlag := flagStr(f, "week-starts-on")
	hasFlags := sourceFlag != "" || sourcePathFlag != "" || siteFlag != "" || weekFlag != ""

	if sourceFlag != "" {
		if sourceFlag != "none" && sourceFlag != "json" {
			return fmt.Errorf("invalid --source %q. Use none or json", sourceFlag)
		}
		patch.SourceType = sourceFlag
	}
	if sourcePathFlag != "" {
		patch.SourcePath = sourcePathFlag
	}
	if siteFlag != "" {
		origin, err := normalizeSiteOrigin(siteFlag)
		if err != nil {
			return err
		}
		patch.SiteOrigin = origin
	}
	if weekFlag != "" {
		if _, ok := parseWeekStartsOn(weekFlag); !ok {
			return fmt.Errorf("invalid --week-starts-on %q. Use mon, tue, wed, thu, fri, sat, or sun", weekFlag)
		}
		patch.WeekStartsOn = strings.ToLower(weekFlag)
	}

	if !hasFlags && isTTY(os.Stdin) {
		reader := bufio.NewReader(os.Stdin)
		ask := func(question string) string {
			fmt.Print(question)
			line, _ := reader.ReadString('\n')
			return strings.TrimSpace(line)
		}
		sourceAnswer := strings.ToLower(ask(fmt.Sprintf("Entry source — none (pass entries in chat, recommended) or json [%s]: ", config.SourceType)))
		if sourceAnswer != "" {
			if sourceAnswer != "none" && sourceAnswer != "json" {
				return fmt.Errorf("invalid source %q", sourceAnswer)
			}
			patch.SourceType = sourceAnswer
		}
		effectiveSource := patch.SourceType
		if effectiveSource == "" {
			effectiveSource = string(config.SourceType)
		}
		if effectiveSource != "none" {
			if pathAnswer := ask(fmt.Sprintf("Path to your JSON entries file [%s]: ", config.SourcePath)); pathAnswer != "" {
				patch.SourcePath = pathAnswer
			}
		}
		if siteAnswer := ask(fmt.Sprintf("SuiteProjects site URL or host (blank to skip) [%s]: ", config.SiteOrigin)); siteAnswer != "" {
			origin, err := normalizeSiteOrigin(siteAnswer)
			if err != nil {
				return err
			}
			patch.SiteOrigin = origin
		}
		weekAnswer := ask(fmt.Sprintf("Timesheet week starts on (mon/tue/wed/thu/fri/sat/sun) [%s]: ", weekStartName(config.WeekStartsOn)))
		if weekAnswer != "" {
			if _, ok := parseWeekStartsOn(weekAnswer); !ok {
				return fmt.Errorf("invalid week start %q", weekAnswer)
			}
			patch.WeekStartsOn = strings.ToLower(weekAnswer)
		}
	}

	if _, err := writeConfigFile(config.ConfigPath, patch); err != nil {
		return err
	}
	saved, err := loadConfig(nil)
	if err != nil {
		return err
	}
	extDir := extractExtensionTo(saved)
	if err := writeProvisionFile(extDir, saved); err != nil {
		return err
	}
	snippet := map[string]any{
		"mcpServers": map[string]any{
			"suiteprojects-timesheets": map[string]any{
				"command": executablePath(),
				"args":    []string{},
			},
		},
	}
	if flagBool(f, "json") {
		data, _ := json.MarshalIndent(map[string]any{"config": saved, "extensionDir": extDir, "mcpSnippet": snippet}, "", "  ")
		fmt.Println(string(data))
		return nil
	}
	fmt.Printf("Config written to %s\n", saved.ConfigPath)
	if saved.SourceType != SourceNone {
		fmt.Printf("Entry source: %s (%s)\n", saved.SourceType, saved.SourcePath)
	} else {
		fmt.Println("Entry source: none — pass entries directly to the tools")
	}
	fmt.Printf("Week starts on: %s\n", weekStartName(saved.WeekStartsOn))
	if saved.SiteOrigin != "" {
		fmt.Printf("Site origin: %s\n", saved.SiteOrigin)
	}
	fmt.Println()
	fmt.Println("Next steps:")
	fmt.Printf("1. Load the browser extension unpacked from: %s\n", extDir)
	fmt.Println("   In the extension popup, Port and token are already provisioned in that folder — open the popup and it should connect by itself. Paste your timesheet site URL there only if your tenant is not a standard *.netsuitesuiteprojectspro.com host.")
	fmt.Println("2. Add this MCP server to your client:")
	snippetJSON, _ := json.MarshalIndent(snippet, "", "  ")
	fmt.Println(string(snippetJSON))
	fmt.Println("3. Run `suiteprojects-timesheets doctor` to verify everything.")
	return nil
}

func isTTY(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func cmdDoctor(f flags) error {
	checks := []DoctorCheck{}
	add := func(name, status, detail string) {
		checks = append(checks, DoctorCheck{Name: name, Status: status, Detail: detail})
	}

	add("Go", "pass", goVersionString())

	config, err := loadConfig(nil)
	if err != nil {
		add("Config", "fail", err.Error())
		return finishDoctor(checks, f)
	}
	initLogger(config)
	if _, statErr := os.Stat(config.ConfigPath); statErr == nil {
		add("Config", "pass", config.ConfigPath)
	} else {
		add("Config", "warn", fmt.Sprintf("No config file yet; defaults in effect. Run `setup` to create %s", config.ConfigPath))
	}

	loaded, err := LoadSource(config)
	if err != nil {
		add("Entry source", "fail", err.Error())
	} else if loaded.Kind == "none" {
		add("Entry source", "pass", "File-less mode: pass `entries` to preview/fill/audit.")
	} else {
		add("Entry source", "pass", fmt.Sprintf("JSON source with %d entries (%s)", len(loaded.Entries), loaded.Label))
	}

	mappings, err := LoadMappings(config.MappingsPath)
	if err != nil {
		add("Mappings", "fail", fmt.Sprintf("Mappings file is corrupt: %s", err.Error()))
	} else {
		add("Mappings", "pass", fmt.Sprintf("%d mapping(s) in %s", len(mappings.Mappings), config.MappingsPath))
	}

	weekDetail := fmt.Sprintf("Timesheet weeks start on %s", weekStartName(config.WeekStartsOn))
	if config.SiteOrigin != "" {
		weekDetail += " for " + config.SiteOrigin
	}
	add("Week start", "pass", weekDetail)

	// Doctor is the post-setup verification step, so it starts the daemon
	// (a no-op when one is already running) instead of reporting it missing
	// until the first bridge tool call. The daemon still exits on idle.
	client, serr := EnsureDaemon(config)
	var status BridgeStatus
	if serr != nil {
		add("Browser extension", "fail", fmt.Sprintf("Bridge daemon could not be started: %v", serr))
	} else if status, err = client.Status(); err != nil {
		add("Browser extension", "warn", fmt.Sprintf("Bridge daemon is up but its status could not be read: %v", err))
	} else if status.Connected {
		detail := "Connected"
		if status.Client != nil && status.Client.Version != nil {
			detail += fmt.Sprintf(" (extension %s)", *status.Client.Version)
		}
		if status.Client != nil && status.Client.URL != nil {
			detail += " — " + *status.Client.URL
		}
		add("Browser extension", "pass", detail)
		if config.SiteOrigin != "" && status.Client != nil && status.Client.URL != nil {
			if !strings.HasPrefix(*status.Client.URL, config.SiteOrigin) {
				tabOrigin, _ := normalizeSiteOrigin(*status.Client.URL)
				add("Site origin", "warn", fmt.Sprintf("Open tab is on %s, config expects %s.", tabOrigin, config.SiteOrigin))
			}
		}
	} else {
		add("Browser extension", "warn", fmt.Sprintf("Bridge daemon is up on port %d but no extension is connected. Load the extension, open your timesheet tab, and Save & Connect in the popup.", status.Port))
	}

	return finishDoctor(checks, f)
}

func finishDoctor(checks []DoctorCheck, f flags) error {
	failed := false
	for _, c := range checks {
		if c.Status == "fail" {
			failed = true
		}
	}
	if flagBool(f, "json") {
		data, _ := json.MarshalIndent(map[string]any{"ok": !failed, "checks": checks}, "", "  ")
		fmt.Println(string(data))
	} else {
		for _, c := range checks {
			fmt.Printf("[%s] %s: %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
		}
	}
	if failed {
		// Returned as an error so main exits non-zero, after printing checks.
		return fmt.Errorf("doctor found failing checks")
	}
	return nil
}

const cliHelp = `suiteprojects-timesheets

The MCP server starts the bridge automatically. This binary is the MCP
server (run with no arguments) and the CLI (run with a command).

Usage:
  suiteprojects-timesheets                    Start the MCP server (stdio)
  suiteprojects-timesheets setup              Write config and extract the browser extension
  suiteprojects-timesheets doctor             Diagnose config, source, bridge and extension
  suiteprojects-timesheets bridge             [--wait] [--probe]
  suiteprojects-timesheets status             [--week 2026-11-24]
  suiteprojects-timesheets preview            [--week 2026-11-24] [--no-bridge] [--stdin | --entries-file <path.json>]
  suiteprojects-timesheets fill               [--week 2026-11-24] [--overwrite] [--force] [--include-incomplete] [--stdin | --entries-file <path.json>]
  suiteprojects-timesheets parse              [--week 2026-11-24] [--json] [--stdin | --entries-file <path.json>]
  suiteprojects-timesheets projects           [--query <text>]
  suiteprojects-timesheets phases             --project "Client : Project"
  suiteprojects-timesheets map                --label <label> --project <'Client : Project'> --phase <phase> [--jira-id <id>] [--notes <text>]
  suiteprojects-timesheets mappings           [--json]
  suiteprojects-timesheets unmap              --label <label>
  suiteprojects-timesheets history            [--status all|submitted|approved|open|to_approve|rejected|archived] [--from <date>] [--to <date>] [--limit <n>]
  suiteprojects-timesheets read               --week <date>
  suiteprojects-timesheets audit              --week <date> | audit --from <date> --to <date>
  suiteprojects-timesheets search             --query <text> [--from <date>] [--to <date>] [--limit <n>]
  suiteprojects-timesheets debugrows
  suiteprojects-timesheets debugdelete

Entries come from the caller by default (MCP entries argument, or CLI
--stdin/--entries-file); a JSON entries file is an optional configured
source (see setup).

Safety:
  fill only fills the open grid and leaves it unsaved. There is no submit command.
  You review the highlighted cells and click Save & Submit yourself.

Setup:
  1. Run "suiteprojects-timesheets setup" (writes config, extracts the extension, prints an MCP snippet).
  2. Load the extracted extension unpacked in your Chromium browser (edge://extensions or chrome://extensions).
  3. Open the SuiteProjects Pro weekly timesheet and the extension popup; port/token are provisioned by setup and it connects by itself (fill them manually only as a fallback).
  4. Verify with "suiteprojects-timesheets doctor".
`

func runCLI(args []string) (exitCode int) {
	defer func() {
		if recovered := recover(); recovered != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", recovered)
			exitCode = 1
		}
	}()
	command := ""
	rest := args
	if len(args) > 0 {
		command = args[0]
		rest = args[1:]
	}
	f := parseFlags(rest)
	var err error
	switch command {
	case "bridge":
		err = cmdBridge(f)
	case "setup":
		err = cmdSetup(f)
	case "doctor":
		err = cmdDoctor(f)
	case "status":
		err = cmdStatus(f)
	case "preview":
		err = cmdPreview(f)
	case "fill":
		err = cmdFill(f)
	case "parse":
		err = cmdParse(f)
	case "map":
		err = cmdMap(f)
	case "mappings":
		err = cmdMappings(f)
	case "unmap":
		err = cmdUnmap(f)
	case "projects":
		err = cmdProjects(f)
	case "history":
		err = cmdHistory(f)
	case "read":
		err = cmdRead(f)
	case "audit":
		err = cmdAudit(f)
	case "search":
		err = cmdSearch(f)
	case "phases":
		err = cmdPhases(f)
	case "debugrows":
		err = cmdDebug("debugRows")
	case "debugdelete":
		err = cmdDebug("debugDelete")
	case "help", "":
		fmt.Print(cliHelp)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", command)
		fmt.Print(cliHelp)
		return 1
	}
	if err != nil {
		// doctor already printed its checks; avoid a duplicate error line for it.
		if command != "doctor" {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
		}
		return 1
	}
	return 0
}
