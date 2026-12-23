package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func domainBoolPtr(v bool) *bool { return &v }

func domainHasWarning(warnings []string, substr string) bool {
	for _, w := range warnings {
		if strings.Contains(w, substr) {
			return true
		}
	}
	return false
}

func domainClearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"TIMESHEET_SOURCE_PATH",
		"TIMESHEET_NOTE_PATH",
		"TIMESHEET_SOURCE_TYPE",
		"SUITEPROJECTS_WEEK_START",
		"SUITEPROJECTS_SITE_ORIGIN",
		"SUITEPROJECTS_MAPPINGS",
		"SUITEPROJECTS_LOGS",
		"SUITEPROJECTS_DATA_DIR",
		"SUITEPROJECTS_BRIDGE_PORT",
		"SUITEPROJECTS_DAEMON_PORT",
	} {
		t.Setenv(key, "")
	}
}

func domainWriteRawConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDomainStartOfSiteWeekSweep(t *testing.T) {
	// want[wso] is the expected start for weekStartsOn wso (0 Sunday .. 6 Saturday).
	cases := []struct {
		iso  string
		want [7]string
	}{
		{"2026-12-13", [7]string{"2026-12-13", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-12"}}, // Sunday
		{"2026-12-14", [7]string{"2026-12-13", "2026-12-14", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-12"}}, // Monday
		{"2026-12-16", [7]string{"2026-12-13", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-10", "2026-12-11", "2026-12-12"}}, // Wednesday
		{"2026-12-19", [7]string{"2026-12-13", "2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-19"}}, // Saturday
		{"2027-01-01", [7]string{"2026-12-27", "2026-12-28", "2026-12-29", "2026-12-30", "2026-12-31", "2027-01-01", "2026-12-26"}}, // Friday, crosses year
	}
	for _, tc := range cases {
		for wso := 0; wso <= 6; wso++ {
			got := startOfSiteWeek(tc.iso, wso)
			if got != tc.want[wso] {
				t.Errorf("startOfSiteWeek(%s, %d) = %s, want %s", tc.iso, wso, got, tc.want[wso])
			}
			parsed, err := parseISODate(got)
			if err != nil {
				t.Fatalf("start %q does not parse: %v", got, err)
			}
			if int(parsed.Weekday()) != wso {
				t.Errorf("start %s weekday = %d, want weekStartsOn %d", got, int(parsed.Weekday()), wso)
			}
			if !isWithinWeek(tc.iso, got) {
				t.Errorf("%s should be within week starting %s", tc.iso, got)
			}
			if end := endOfSiteWeek(tc.iso, wso); diffDays(got, end) != 6 {
				t.Errorf("endOfSiteWeek(%s, %d) = %s, want 6 days after %s", tc.iso, wso, end, got)
			}
		}
	}
	for _, wso := range []int{0, 1, 6} {
		if got := startOfSiteWeek("bogus", wso); got != "bogus" {
			t.Errorf("invalid input should pass through, got %q", got)
		}
		if got := startOfSiteWeek("", wso); got != "" {
			t.Errorf("empty input should pass through, got %q", got)
		}
	}
}

func TestDomainIsWithinWeekSweep(t *testing.T) {
	const weekStart = "2026-12-14" // Monday
	cases := []struct {
		iso  string
		want bool
	}{
		{"2026-12-12", false},
		{"2026-12-13", false},
		{"2026-12-14", true},
		{"2026-12-15", true},
		{"2026-12-16", true},
		{"2026-12-17", true},
		{"2026-12-18", true},
		{"2026-12-19", true},
		{"2026-12-20", true},
		{"2026-12-21", false},
		{"2026-12-22", false},
	}
	for _, tc := range cases {
		if got := isWithinWeek(tc.iso, weekStart); got != tc.want {
			t.Errorf("isWithinWeek(%s, %s) = %v, want %v", tc.iso, weekStart, got, tc.want)
		}
	}
}

func TestDomainDateHelpersBoundaries(t *testing.T) {
	addCases := []struct {
		iso  string
		days int
		want string
	}{
		{"2026-12-31", 1, "2027-01-01"},
		{"2027-01-01", -1, "2026-12-31"},
		{"2026-03-01", -1, "2026-02-28"},
		{"2024-03-01", -1, "2024-02-29"},
		{"2024-02-28", 2, "2024-03-01"},
		{"2026-12-07", 0, "2026-12-07"},
		{"2026-12-07", 6, "2026-12-13"},
		{"bogus", 3, "bogus"},
		{"", -1, ""},
	}
	for _, tc := range addCases {
		if got := addDays(tc.iso, tc.days); got != tc.want {
			t.Errorf("addDays(%q, %d) = %q, want %q", tc.iso, tc.days, got, tc.want)
		}
	}
	diffCases := []struct {
		from, to string
		want     int
	}{
		{"2026-12-07", "2026-12-07", 0},
		{"2026-12-07", "2026-12-14", 7},
		{"2026-12-14", "2026-12-07", -7},
		{"2024-02-28", "2024-03-01", 2},
		{"2026-02-28", "2026-03-01", 1},
		{"bogus", "2026-12-07", 0},
		{"2026-12-07", "bogus", 0},
	}
	for _, tc := range diffCases {
		if got := diffDays(tc.from, tc.to); got != tc.want {
			t.Errorf("diffDays(%q, %q) = %d, want %d", tc.from, tc.to, got, tc.want)
		}
	}
	validCases := []struct {
		iso  string
		want bool
	}{
		{"2024-02-29", true},
		{"2026-02-29", false},
		{"2026-12-07", true},
		{"2026-12-7", false},
		{"2026-12-07 ", false},
		{"", false},
		{"abcd-ef-gh", false},
		{"2026-13-01", false},
	}
	for _, tc := range validCases {
		if got := isValidISODate(tc.iso); got != tc.want {
			t.Errorf("isValidISODate(%q) = %v, want %v", tc.iso, got, tc.want)
		}
	}
	if _, err := parseISODate("2026-02-30"); err == nil {
		t.Error("parseISODate should reject 2026-02-30")
	}
	weekdayCases := []struct{ iso, want string }{
		{"2026-12-13", "Sun"}, {"2026-12-14", "Mon"}, {"2026-12-15", "Tue"},
		{"2026-12-16", "Wed"}, {"2026-12-17", "Thu"}, {"2026-12-18", "Fri"},
		{"2026-12-19", "Sat"}, {"bogus", "?"}, {"", "?"},
	}
	for _, tc := range weekdayCases {
		if got := weekdayShort(tc.iso); got != tc.want {
			t.Errorf("weekdayShort(%q) = %q, want %q", tc.iso, got, tc.want)
		}
	}
	formatCases := []struct{ iso, want string }{
		{"2026-12-07", "Mon 7 Dec"},
		{"2026-12-14", "Mon 14 Dec"},
		{"2027-01-01", "Fri 1 Jan"},
		{"bogus", "bogus"},
	}
	for _, tc := range formatCases {
		if got := formatDay(tc.iso); got != tc.want {
			t.Errorf("formatDay(%q) = %q, want %q", tc.iso, got, tc.want)
		}
	}
	rangeCases := []struct{ start, end, want string }{
		{"2026-12-05", "2026-12-11", "Dec 5 - Dec 11, 2026"},
		{"2026-12-30", "2027-01-05", "Dec 30 - Jan 5, 2027"},
		{"bogus", "2026-12-11", "bogus - 2026-12-11"},
		{"2026-12-05", "bogus", "2026-12-05 - bogus"},
	}
	for _, tc := range rangeCases {
		if got := formatRange(tc.start, tc.end); got != tc.want {
			t.Errorf("formatRange(%q, %q) = %q, want %q", tc.start, tc.end, got, tc.want)
		}
	}
	padCases := []struct{ in, want string }{
		{"7", "07"}, {"12", "12"}, {"0", "00"}, {"x", "x"}, {"", ""},
	}
	for _, tc := range padCases {
		if got := pad2Str(tc.in); got != tc.want {
			t.Errorf("pad2Str(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	before := time.Now().Format(isoLayout)
	gotToday := todayISO()
	after := time.Now().Format(isoLayout)
	if gotToday != before && gotToday != after {
		t.Errorf("todayISO() = %q, want %q or %q", gotToday, before, after)
	}
	if !isValidISODate(gotToday) {
		t.Errorf("todayISO() = %q is not a valid ISO date", gotToday)
	}
}

func TestDomainRequestedWeekDateFallbacks(t *testing.T) {
	cases := []struct {
		name    string
		weekArg string
		entries []TimeEntryInput
		want    string
	}{
		{"explicit ISO wins", "2026-12-16", []TimeEntryInput{{Date: "2026-12-15"}}, "2026-12-16"},
		{"explicit dotted", "16.12.2026", []TimeEntryInput{{Date: "2026-12-15"}}, "2026-12-16"},
		{"explicit dotted dashes", "16-12-2026", []TimeEntryInput{{Date: "2026-12-15"}}, "2026-12-16"},
		{"invalid explicit falls back to entry", "bogus", []TimeEntryInput{{Date: "2026-12-15"}}, "2026-12-15"},
		{"invalid calendar explicit falls back", "31.02.2026", []TimeEntryInput{{Date: "15.12.2026"}}, "2026-12-15"},
		{"empty entry dates skipped", "", []TimeEntryInput{{Date: ""}, {Date: "2026-12-15"}}, "2026-12-15"},
		{"invalid entry date skipped", "", []TimeEntryInput{{Date: "not-a-date"}, {Date: "15.12.2026"}}, "2026-12-15"},
		{"all invalid gives empty", "", []TimeEntryInput{{Date: ""}, {Date: "bogus"}}, ""},
		{"no entries gives empty", "", nil, ""},
		{"invalid explicit and no entries", "bogus", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := requestedWeekDate(tc.weekArg, tc.entries); got != tc.want {
				t.Errorf("requestedWeekDate(%q, %+v) = %q, want %q", tc.weekArg, tc.entries, got, tc.want)
			}
		})
	}
}

func TestDomainParseWeekArgVariants(t *testing.T) {
	good := []struct{ in, want string }{
		{"2026-12-07", "2026-12-07"},
		{"07.12.2026", "2026-12-07"},
		{"7.12.2026", "2026-12-07"},
		{"07-12-2026", "2026-12-07"},
		{"7-1-2026", "2026-01-07"},
	}
	for _, tc := range good {
		if got, err := parseWeekArg(tc.in); err != nil || got != tc.want {
			t.Errorf("parseWeekArg(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
		}
	}
	bad := []string{"", "hello", "2026/12/07", "31.02.2026", "2026-02-30", "07.12.26", "2026-13-01"}
	for _, in := range bad {
		if got, err := parseWeekArg(in); err == nil {
			t.Errorf("parseWeekArg(%q) = %q, want error", in, got)
		} else if !strings.Contains(err.Error(), "could not parse week") {
			t.Errorf("parseWeekArg(%q) error = %v, want parse guidance", in, err)
		}
	}
}

func TestDomainDefaultWeekStartFallbacks(t *testing.T) {
	h2 := floatPtr(2)
	weeks := []EntryWeek{
		{Start: "2026-12-05", End: "2026-12-11", Days: []EntryDay{
			{Date: "2026-12-07", Entries: []SourceEntry{{Date: "2026-12-07", Done: false, Hours: h2}}},
			{Date: "2026-12-08", Entries: []SourceEntry{{Date: "2026-12-08", Done: true, Hours: floatPtr(1)}}},
		}},
		{Start: "2026-12-12", End: "2026-12-18", Days: []EntryDay{
			{Date: "2026-12-14", Entries: []SourceEntry{{Date: "2026-12-14", Done: false, Hours: h2}}},
			{Date: "2026-12-15", Entries: []SourceEntry{{Date: "2026-12-15", Done: true, Hours: nil}}},
		}},
	}
	parsed := ParsedEntries{Weeks: weeks}
	// Latest week has no done entry with hours, so the older done entry on
	// 2026-12-08 decides the week.
	if got := defaultWeekStart(parsed, 6); got != "2026-12-05" {
		t.Errorf("Saturday defaultWeekStart = %s, want 2026-12-05", got)
	}
	if got := defaultWeekStart(parsed, 1); got != "2026-12-07" {
		t.Errorf("Monday defaultWeekStart = %s, want 2026-12-07", got)
	}

	noDone := ParsedEntries{Weeks: []EntryWeek{
		{Start: "2026-12-05", End: "2026-12-11", Days: []EntryDay{
			{Date: "2026-12-08", Entries: []SourceEntry{{Date: "2026-12-08", Done: false, Hours: h2}}},
		}},
		{Start: "2026-12-12", End: "2026-12-18", Days: []EntryDay{
			{Date: "2026-12-14", Entries: []SourceEntry{{Date: "2026-12-14", Done: false, Hours: h2}}},
			{Date: "2026-12-15", Entries: []SourceEntry{{Date: "2026-12-15", Done: false, Hours: h2}}},
		}},
	}}
	// No qualifying entry anywhere: fall back to the latest week first day.
	if got := defaultWeekStart(noDone, 6); got != "2026-12-12" {
		t.Errorf("no-done Saturday fallback = %s, want 2026-12-12", got)
	}
	if got := defaultWeekStart(noDone, 1); got != "2026-12-14" {
		t.Errorf("no-done Monday fallback = %s, want 2026-12-14", got)
	}

	emptyLatest := ParsedEntries{Weeks: []EntryWeek{
		{Start: "2026-12-05", End: "2026-12-11", Days: []EntryDay{
			{Date: "2026-12-08", Entries: []SourceEntry{{Date: "2026-12-08", Done: false, Hours: nil}}},
		}},
		{Start: "2026-12-19", End: "2026-12-25"},
	}}
	// Latest week has no days: fall back to its Start.
	if got := defaultWeekStart(emptyLatest, 6); got != "2026-12-19" {
		t.Errorf("empty-latest Saturday fallback = %s, want 2026-12-19", got)
	}
	if got := defaultWeekStart(emptyLatest, 1); got != "2026-12-14" {
		t.Errorf("empty-latest Monday fallback = %s, want 2026-12-14", got)
	}

	for wso := 0; wso <= 6; wso++ {
		got := defaultWeekStart(ParsedEntries{}, wso)
		parsedDate, err := parseISODate(got)
		if err != nil || int(parsedDate.Weekday()) != wso {
			t.Errorf("empty defaultWeekStart(wso=%d) = %q, want a %s-start date", wso, got, weekdayShortNames[wso])
		}
	}
}

func TestDomainPreviewEmptyEntries(t *testing.T) {
	preview := BuildPreviewFromEntries(nil, MappingFile{}, PreviewOptions{
		WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true,
	})
	if preview.WeekStart != "2026-12-05" || preview.WeekEnd != "2026-12-11" {
		t.Errorf("empty preview week = %s..%s, want 2026-12-05..2026-12-11", preview.WeekStart, preview.WeekEnd)
	}
	if preview.Entries == nil || len(preview.Entries) != 0 {
		t.Errorf("empty preview entries should be a non-nil empty slice, got %#v", preview.Entries)
	}
	if len(preview.Totals.Days) != 7 {
		t.Errorf("empty preview should have 7 day totals, got %d", len(preview.Totals.Days))
	}
	for date, total := range preview.Totals.Days {
		if total.Planned != 0 || total.Declared != nil {
			t.Errorf("day %s total = %+v, want planned 0 and declared nil", date, total)
		}
	}
	if len(preview.Warnings) != 5 || !domainHasWarning(preview.Warnings, "No entries for Mon 7 Dec (Mon).") {
		t.Errorf("empty Saturday week warnings = %v, want 5 weekday no-entry warnings", preview.Warnings)
	}
	if got := FormatPreviewTable(preview); !strings.Contains(got, "no timesheet found yet") {
		t.Errorf("empty preview table should say no timesheet found yet:\n%s", got)
	}

	monday := BuildPreviewFromEntries([]TimeEntryInput{}, MappingFile{}, PreviewOptions{WeekStartsOn: 1})
	parsedStart, err := parseISODate(monday.WeekStart)
	if err != nil || int(parsedStart.Weekday()) != 1 {
		t.Errorf("empty Monday preview start = %q, want a Monday", monday.WeekStart)
	}
	if diffDays(monday.WeekStart, monday.WeekEnd) != 6 || len(monday.Entries) != 0 || len(monday.Warnings) != 5 {
		t.Errorf("empty Monday preview = %+v warnings %v", monday, monday.Warnings)
	}

	ts := &TimesheetInfo{
		PeriodStart: strPtr("2026-12-14"), PeriodEnd: strPtr("2026-12-20"),
		Status: strPtr("Open"), TotalHours: 9,
		Entries: []TimesheetEntry{{Date: strPtr("2026-12-15"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Hours: 9}},
	}
	withTS := BuildPreviewFromEntries(nil, MappingFile{}, PreviewOptions{WeekStartsOn: 6, Timesheet: ts})
	if withTS.WeekStart != "2026-12-14" || withTS.Totals.Existing != 9 || len(withTS.Entries) != 0 {
		t.Errorf("empty plan against timesheet = week %s existing %v entries %d", withTS.WeekStart, withTS.Totals.Existing, len(withTS.Entries))
	}
	if !domainHasWarning(withTS.Warnings, "OpenAir has an entry not in the plan: 2026-12-15") {
		t.Errorf("expected not-in-plan warning, got %v", withTS.Warnings)
	}
	if len(withTS.Warnings) != 6 {
		t.Errorf("expected 5 no-entry warnings plus 1 not-in-plan, got %v", withTS.Warnings)
	}
}

func TestDomainPreviewMissingUnmappedSkippedMatrix(t *testing.T) {
	cases := []struct {
		name        string
		entry       TimeEntryInput
		requireDone bool
		wantStatus  string
		wantPlanned float64
		wantWarning string
		unwant      string
	}{
		{
			name: "missing hours requireDone on", requireDone: true, wantStatus: "missing-hours", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 0},
			wantWarning: "1 entry has no hours.",
		},
		{
			name: "missing hours requireDone off", requireDone: false, wantStatus: "missing-hours", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 0},
			wantWarning: "1 entry has no hours.",
		},
		{
			name: "not done skipped when requireDone", requireDone: true, wantStatus: "skipped", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 5, Done: domainBoolPtr(false)},
			wantWarning: "Mon 7 Dec: 1 entry is not marked done and will not be filled.",
		},
		{
			name: "not done ready when requireDone off", requireDone: false, wantStatus: "ready", wantPlanned: 5,
			entry: TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 5, Done: domainBoolPtr(false)},
		},
		{
			name: "skipped wins over missing hours", requireDone: true, wantStatus: "skipped", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 0, Done: domainBoolPtr(false)},
			wantWarning: "Mon 7 Dec: 1 entry is not marked done and will not be filled.",
			unwant:      "has no hours",
		},
		{
			name: "missing hours wins over skipped when not required", requireDone: false, wantStatus: "missing-hours", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "ACME-1795", Hours: 0, Done: domainBoolPtr(false)},
			wantWarning: "1 entry has no hours.",
		},
		{
			name: "unmapped still counts planned hours", requireDone: true, wantStatus: "unmapped", wantPlanned: 2,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "UNKNOWN-999", Hours: 2},
			wantWarning: "1 entry has no project/phase mapping.",
		},
		{
			name: "missing hours wins over unmapped", requireDone: true, wantStatus: "missing-hours", wantPlanned: 0,
			entry:       TimeEntryInput{Date: "2026-12-07", Label: "UNKNOWN-999", Hours: 0},
			wantWarning: "1 entry has no hours.", unwant: "no project/phase mapping",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			preview := BuildPreviewFromEntries([]TimeEntryInput{tc.entry}, testMappings(), PreviewOptions{
				WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: tc.requireDone,
			})
			if len(preview.Entries) != 1 {
				t.Fatalf("expected 1 entry, got %+v", preview.Entries)
			}
			got := preview.Entries[0]
			if got.Status != tc.wantStatus {
				t.Errorf("status = %q, want %q", got.Status, tc.wantStatus)
			}
			if preview.Totals.Planned != tc.wantPlanned || preview.Totals.Days["2026-12-07"].Planned != tc.wantPlanned {
				t.Errorf("planned total = %v day = %v, want %v", preview.Totals.Planned, preview.Totals.Days["2026-12-07"].Planned, tc.wantPlanned)
			}
			if tc.wantWarning != "" && !domainHasWarning(preview.Warnings, tc.wantWarning) {
				t.Errorf("warnings %v do not contain %q", preview.Warnings, tc.wantWarning)
			}
			if tc.unwant != "" && domainHasWarning(preview.Warnings, tc.unwant) {
				t.Errorf("warnings %v should not contain %q", preview.Warnings, tc.unwant)
			}
			if tc.name == "not done ready when requireDone off" && domainHasWarning(preview.Warnings, "will not be filled") {
				t.Errorf("ready not-done entry should not warn about filling: %v", preview.Warnings)
			}
		})
	}

	plurals := []struct {
		name        string
		entries     []TimeEntryInput
		opts        PreviewOptions
		wantWarning string
	}{
		{
			name: "two unmapped",
			entries: []TimeEntryInput{
				{Date: "2026-12-07", Label: "UNKNOWN-1", Hours: 1},
				{Date: "2026-12-07", Label: "UNKNOWN-2", Hours: 1},
			},
			opts:        PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true},
			wantWarning: "2 entries have no project/phase mapping.",
		},
		{
			name: "two missing hours",
			entries: []TimeEntryInput{
				{Date: "2026-12-07", Label: "ACME-1795", Hours: 0},
				{Date: "2026-12-07", Label: "ACME-1795", Hours: 0},
			},
			opts:        PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6},
			wantWarning: "2 entries have no hours.",
		},
		{
			name: "two skipped same day",
			entries: []TimeEntryInput{
				{Date: "2026-12-07", Label: "ACME-1795", Hours: 1, Done: domainBoolPtr(false)},
				{Date: "2026-12-07", Label: "ACME-1795", Hours: 2, Done: domainBoolPtr(false)},
			},
			opts:        PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true},
			wantWarning: "Mon 7 Dec: 2 entries are not marked done and will not be filled.",
		},
	}
	for _, tc := range plurals {
		t.Run(tc.name, func(t *testing.T) {
			preview := BuildPreviewFromEntries(tc.entries, testMappings(), tc.opts)
			if !domainHasWarning(preview.Warnings, tc.wantWarning) {
				t.Errorf("warnings %v do not contain %q", preview.Warnings, tc.wantWarning)
			}
		})
	}
}

func TestDomainPreviewWeekGroupingMondayVsSaturday(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-12", Label: "ACME-1795", Hours: 1},
		{Date: "2026-12-13", Label: "ACME-1795", Hours: 1},
		{Date: "2026-12-14", Label: "ACME-1795", Hours: 1},
	}
	sat := BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{WeekStartsOn: 6, RequireDone: true})
	if sat.WeekStart != "2026-12-12" || sat.WeekEnd != "2026-12-18" || len(sat.Entries) != 3 {
		t.Errorf("Saturday grouping = %s..%s with %d entries, want 2026-12-12..2026-12-18 with 3", sat.WeekStart, sat.WeekEnd, len(sat.Entries))
	}
	if len(sat.SourceWeeks) != 1 || sat.SourceWeeks[0] != "2026-12-12..2026-12-14" {
		t.Errorf("Saturday source weeks = %v", sat.SourceWeeks)
	}
	mon := BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{WeekStartsOn: 1, RequireDone: true})
	if mon.WeekStart != "2026-12-14" || mon.WeekEnd != "2026-12-20" || len(mon.Entries) != 1 || mon.Entries[0].Date != "2026-12-14" {
		t.Errorf("Monday grouping = %s..%s with %+v, want only 2026-12-14", mon.WeekStart, mon.WeekEnd, mon.Entries)
	}

	// An explicit Sunday week argument is normalized to the configured start.
	explicitSat := BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{WeekStart: "2026-12-13", WeekStartsOn: 6})
	if explicitSat.WeekStart != "2026-12-12" || len(explicitSat.Entries) != 3 {
		t.Errorf("explicit week under Saturday config = %s with %d entries", explicitSat.WeekStart, len(explicitSat.Entries))
	}
	explicitMon := BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{WeekStart: "2026-12-13", WeekStartsOn: 1})
	if explicitMon.WeekStart != "2026-12-07" || len(explicitMon.Entries) != 2 {
		t.Errorf("explicit week under Monday config = %s with %d entries, want 2026-12-07 with Sat and Sun", explicitMon.WeekStart, len(explicitMon.Entries))
	}

	// Bounds are inclusive on both ends of the Saturday week.
	bounds := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-04", Label: "ACME-1795", Hours: 1},
		{Date: "2026-12-05", Label: "ACME-1795", Hours: 1},
		{Date: "2026-12-11", Label: "ACME-1795", Hours: 1},
		{Date: "2026-12-12", Label: "ACME-1795", Hours: 1},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6})
	if len(bounds.Entries) != 2 || bounds.Entries[0].Date != "2026-12-05" || bounds.Entries[1].Date != "2026-12-11" {
		t.Errorf("inclusive bounds entries = %+v", bounds.Entries)
	}

	sorted := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-08", Label: "Bravo", Hours: 1, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
		{Date: "2026-12-07", Label: "Zulu", Hours: 1, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
		{Date: "2026-12-07", Label: "Alpha", Hours: 1, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6})
	wantLabels := []string{"Alpha", "Zulu", "Bravo"}
	if len(sorted.Entries) != len(wantLabels) {
		t.Fatalf("sorted entries = %+v", sorted.Entries)
	}
	for i, want := range wantLabels {
		if sorted.Entries[i].Label != want {
			t.Errorf("sorted entry %d label = %q, want %q", i, sorted.Entries[i].Label, want)
		}
	}
}

func TestDomainPreviewTimesheetPeriodOverrides(t *testing.T) {
	mondayTS := &TimesheetInfo{
		PeriodStart: strPtr("2026-12-14"), PeriodEnd: strPtr("2026-12-20"),
		Status: strPtr("Open"), TotalHours: 0, Found: true,
	}
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-12", Label: "ACME-1795", Hours: 9},
		{Date: "2026-12-13", Label: "ACME-1795", Hours: 9},
		{Date: "2026-12-14", Label: "ACME-1795", Hours: 2},
		{Date: "2026-12-15", Label: "ACME-1795", Hours: 1},
	}, testMappings(), PreviewOptions{WeekStartsOn: 6, RequireDone: true, Timesheet: mondayTS})
	if preview.WeekStart != "2026-12-14" || preview.WeekEnd != "2026-12-20" || len(preview.Entries) != 2 {
		t.Errorf("Monday grid period override = %s..%s with %+v", preview.WeekStart, preview.WeekEnd, preview.Entries)
	}
	if preview.Totals.Planned != 3 {
		t.Errorf("planned under Monday period = %v, want 3", preview.Totals.Planned)
	}

	// An empty PeriodStart pointer must not override the configured week.
	emptyStartTS := &TimesheetInfo{
		PeriodStart: strPtr(""), Status: strPtr("Open"), TotalHours: 7,
	}
	fallback := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 2},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, Timesheet: emptyStartTS})
	if fallback.WeekStart != "2026-12-05" || fallback.WeekEnd != "2026-12-11" || len(fallback.Entries) != 1 {
		t.Errorf("empty PeriodStart fallback = %s..%s with %+v", fallback.WeekStart, fallback.WeekEnd, fallback.Entries)
	}
	if fallback.Totals.Existing != 7 {
		t.Errorf("existing total should trust the timesheet TotalHours field, got %v", fallback.Totals.Existing)
	}

	// PeriodEnd alone shortens the week even when PeriodStart is absent.
	endOnlyTS := &TimesheetInfo{PeriodEnd: strPtr("2026-12-09"), Status: strPtr("Open")}
	shortened := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 2},
		{Date: "2026-12-10", Label: "ACME-1795", Hours: 3},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, Timesheet: endOnlyTS})
	if shortened.WeekStart != "2026-12-05" || shortened.WeekEnd != "2026-12-09" || len(shortened.Entries) != 1 {
		t.Errorf("PeriodEnd override = %s..%s with %+v", shortened.WeekStart, shortened.WeekEnd, shortened.Entries)
	}
}

func TestDomainPreviewSlotMatchingExtended(t *testing.T) {
	// Normalized project/phase keys match across punctuation and case, the
	// planned slot total spans two labels, and zero-hour or dateless
	// existing rows are ignored entirely.
	ts := &TimesheetInfo{
		TimesheetID: strPtr("777001"), PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Open"), TotalHours: 5,
		Entries: []TimesheetEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "acme acme platform 2026", Phase: "platform engineer", Hours: 2, JiraID: "OTHER-1", Row: 1},
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 3, Row: 2},
			{Date: strPtr("2026-12-08"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 0, Row: 3},
			{Date: nil, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 99, Row: 4},
		},
	}
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "work one", Hours: 2, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
		{Date: "2026-12-07", Label: "work two", Hours: 3, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true, Timesheet: ts})
	for _, e := range preview.Entries {
		if !e.Existing || e.Conflict != nil {
			t.Errorf("normalized split slot entry %+v should be existing without conflict", e)
		}
		if !domainHasWarning(e.Warnings, "Already present in OpenAir with the same hours.") {
			t.Errorf("entry %q missing already-present warning: %v", e.Label, e.Warnings)
		}
	}
	if domainHasWarning(preview.Warnings, "entry not in the plan") {
		t.Errorf("zero-hour and dateless rows should be ignored, warnings %v", preview.Warnings)
	}

	// The same planned slot total against a different existing total
	// conflicts on every entry in the slot, and a separate existing slot
	// with no planned counterpart is reported as not in the plan.
	ts2 := &TimesheetInfo{
		PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"), Status: strPtr("Open"), TotalHours: 10,
		Entries: []TimesheetEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 4, Row: 1},
			{Date: strPtr("2026-12-08"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Hours: 6, Row: 2},
		},
	}
	conflict := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "work one", Hours: 2, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
		{Date: "2026-12-07", Label: "work two", Hours: 3, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true, Timesheet: ts2})
	for _, e := range conflict.Entries {
		if e.Existing || e.Conflict == nil {
			t.Fatalf("conflicting slot entry %+v should have a conflict and not be existing", e)
		}
		if !strings.Contains(*e.Conflict, "already has 4h") || !strings.Contains(*e.Conflict, "entries total 5h") {
			t.Errorf("conflict text = %q, want 4h existing vs 5h planned", *e.Conflict)
		}
	}
	if !domainHasWarning(conflict.Warnings, "OpenAir has an entry not in the plan: 2026-12-08") ||
		!domainHasWarning(conflict.Warnings, "Globex : Globex - Internal / Internal activities") ||
		!domainHasWarning(conflict.Warnings, "6h") {
		t.Errorf("not-in-plan warning missing, got %v", conflict.Warnings)
	}
	if conflict.Totals.Existing != 10 {
		t.Errorf("existing total = %v, want the timesheet TotalHours 10", conflict.Totals.Existing)
	}

	// Slot identity includes the date: the same project and phase on a
	// different day does not match.
	ts3 := &TimesheetInfo{
		PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Entries: []TimesheetEntry{{Date: strPtr("2026-12-08"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 2}},
	}
	otherDay := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "work one", Hours: 2, ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, Timesheet: ts3})
	if len(otherDay.Entries) != 1 || otherDay.Entries[0].Existing || otherDay.Entries[0].Conflict != nil {
		t.Errorf("other-day slot entry = %+v, want neither existing nor conflict", otherDay.Entries)
	}
	if !domainHasWarning(otherDay.Warnings, "entry not in the plan: 2026-12-08") {
		t.Errorf("other-day existing slot should be reported, got %v", otherDay.Warnings)
	}
}

func TestDomainPreviewSlotMatchingPrefixedPhase(t *testing.T) {
	ts := &TimesheetInfo{
		PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Open"), TotalHours: 3,
		Entries: []TimesheetEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", Hours: 3},
		},
	}
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 3},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true, Timesheet: ts})
	if len(preview.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %+v", preview.Entries)
	}
	entry := preview.Entries[0]
	if strVal(entry.Phase) != "Platform Engineer" {
		t.Errorf("planned phase = %q, want plain Platform Engineer", strVal(entry.Phase))
	}
	if !entry.Existing || entry.Conflict != nil {
		t.Errorf("prefixed existing slot entry %+v should be existing without conflict", entry)
	}
	if domainHasWarning(preview.Warnings, "entry not in the plan: 2026-12-07") {
		t.Errorf("prefixed existing slot should not be reported as not in the plan, warnings %v", preview.Warnings)
	}
}

func TestDomainFormatPreviewTableAndHelpers(t *testing.T) {
	hoursCases := []struct {
		in   float64
		want string
	}{
		{0, "0h"}, {8, "8h"}, {-2, "-2h"}, {1.5, "1.5h"}, {2.25, "2.25h"}, {1.234, "1.23h"}, {0.5, "0.5h"},
	}
	for _, tc := range hoursCases {
		if got := fmtHours(tc.in); got != tc.want {
			t.Errorf("fmtHours(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := fmtHoursPtr(nil); got != "?" {
		t.Errorf("fmtHoursPtr(nil) = %q, want ?", got)
	}
	if got := fmtHoursPtr(floatPtr(2.5)); got != "2.5h" {
		t.Errorf("fmtHoursPtr(2.5) = %q, want 2.5h", got)
	}
	cellCases := []struct{ in, want string }{
		{" a|b\nc ", `a\|b c`},
		{"", ""},
		{"||", `\|\|`},
		{"plain", "plain"},
	}
	for _, tc := range cellCases {
		if got := previewCell(tc.in); got != tc.want {
			t.Errorf("previewCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	ts := &TimesheetInfo{
		TimesheetID: strPtr("451604"), PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Open"), TotalHours: 3,
		Entries: []TimesheetEntry{{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", Hours: 3}},
	}
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-2180", Hours: 3, Notes: "note|one\ntwo"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, Timesheet: ts})
	table := FormatPreviewTable(preview)
	for _, want := range []string{
		"Week: Dec 5 - Dec 11, 2026",
		"timesheet 451604",
		"Open",
		"| Date | Label | Project / Phase | JIRA ID | Notes | Hours | Status |",
		"Mon 7 Dec",
		"ACME-2180",
		"Acme : Acme - Platform 2026 / 4: Platform Engineer",
		`note\|one two`,
		"3h",
		"ready, already present",
		"Planned: 3h",
		"Already in OpenAir: 3h",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("preview table missing %q:\n%s", want, table)
		}
	}

	unmapped := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "UNKNOWN|1\ncontinued", Hours: 2},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6})
	unmappedTable := FormatPreviewTable(unmapped)
	for _, want := range []string{`UNKNOWN\|1 continued`, "\u2014", "unmapped", "Warnings:"} {
		if !strings.Contains(unmappedTable, want) {
			t.Errorf("unmapped preview table missing %q:\n%s", want, unmappedTable)
		}
	}
}

func TestDomainAuditMatchingNormalizedAndSummed(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-2180", Hours: 2, Notes: "alpha"},
		{Date: "2026-12-07", Label: "ACME-2180", Hours: 3, Notes: "beta"},
	}
	saved := SavedReport{
		TimesheetID: strPtr("451604"), PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Submitted"), TotalHours: 5,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "acme acme platform 2026", Phase: "Platform Engineer", JiraID: "acme-2180", Notes: "alpha", Hours: 2},
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "4. Platform Engineer", JiraID: "ACME-2180", Notes: "beta", Hours: 3},
		},
	}
	result := AuditEntries(entries, testMappings(), saved, "2026-12-05")
	if !result.Matched {
		t.Fatalf("normalized summed audit should match, got %+v", result)
	}
	if result.EntryTotal != 5 || result.SavedTotal != 5 || result.WeekEnd != "2026-12-11" {
		t.Errorf("audit totals/week = entry %v saved %v end %s", result.EntryTotal, result.SavedTotal, result.WeekEnd)
	}
	if len(result.Days) != 1 || result.Days[0].Date != "2026-12-07" || result.Days[0].EntryHours != 5 || result.Days[0].SavedHours != 5 || result.Days[0].Difference != 0 {
		t.Errorf("audit days = %+v", result.Days)
	}
	if len(result.Missing) != 0 || len(result.Extra) != 0 || len(result.HoursDifferences) != 0 || len(result.FieldDifferences) != 0 || len(result.EntryIssues) != 0 {
		t.Errorf("matched audit should have no differences, got %+v", result)
	}
}

func TestDomainAuditMissingExtraAndJiraMismatch(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 3},
		{Date: "2026-12-08", Label: "Internal - K8s course", Hours: 2},
		{Date: "2026-12-10", Label: "ACME-2180", Hours: 1},
	}
	saved := SavedReport{
		Status: strPtr("Submitted"),
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-9999", Hours: 3},
			{Date: strPtr("2026-12-09"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Notes: "extra work", Hours: 4},
			{Date: strPtr("2026-12-10"), ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", JiraID: "ACME-2180", Hours: 1},
		},
	}
	result := AuditEntries(entries, testMappings(), saved, "2026-12-05")
	if result.Matched {
		t.Fatalf("jira mismatch audit should not match: %+v", result)
	}
	if len(result.Missing) != 2 || len(result.Extra) != 2 {
		t.Fatalf("missing = %+v extra = %+v", result.Missing, result.Extra)
	}
	if result.Missing[0].JiraID != "ACME-1795" || result.Missing[1].Date != "2026-12-08" || result.Missing[1].JiraID != "" || result.Missing[1].Hours != 2 {
		t.Errorf("missing slots = %+v", result.Missing)
	}
	if result.Extra[0].JiraID != "ACME-9999" || result.Extra[0].SavedHours != 3 || result.Extra[1].Date != "2026-12-09" || result.Extra[1].JiraID != "" || result.Extra[1].SavedHours != 4 {
		t.Errorf("extra slots = %+v", result.Extra)
	}
	if len(result.HoursDifferences) != 0 || len(result.FieldDifferences) != 0 {
		t.Errorf("jira mismatch should be missing plus extra, not diffs: %+v %+v", result.HoursDifferences, result.FieldDifferences)
	}
	if result.EntryTotal != 6 || result.SavedTotal != 8 {
		t.Errorf("totals entry %v saved %v, want 6 and fallback sum 8 when TotalHours is unset", result.EntryTotal, result.SavedTotal)
	}
	wantDays := map[string]AuditDayRow{}
	for _, d := range result.Days {
		wantDays[d.Date] = d
	}
	if len(wantDays) != 4 || wantDays["2026-12-07"].Difference != 0 || wantDays["2026-12-08"].Difference != -2 || wantDays["2026-12-09"].Difference != 4 || wantDays["2026-12-10"].Difference != 0 {
		t.Errorf("day rows = %+v", result.Days)
	}
	text := FormatAuditResult(result, nil)
	for _, want := range []string{
		"In entries but missing in saved timesheet:",
		"In saved timesheet but not in entries:",
		"ACME-1795", "ACME-9999", "(no JIRA ID)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("audit format missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Saved entries (") {
		t.Errorf("nil saved report should not add a saved entries table:\n%s", text)
	}
}

func TestDomainAuditHoursAndNotesDifferences(t *testing.T) {
	hoursSaved := SavedReport{
		Status: strPtr("Submitted"),
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795", Notes: "same note", Hours: 2},
		},
	}
	hoursResult := AuditEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 3, Notes: "same note"},
	}, testMappings(), hoursSaved, "2026-12-05")
	if hoursResult.Matched || len(hoursResult.HoursDifferences) != 1 || len(hoursResult.FieldDifferences) != 0 {
		t.Fatalf("hours diff audit = %+v", hoursResult)
	}
	diff := hoursResult.HoursDifferences[0]
	if diff.Date != "2026-12-07" || diff.EntryHours != 3 || diff.SavedHours != 2 || diff.JiraID != "ACME-1795" {
		t.Errorf("hours difference = %+v", diff)
	}
	if hoursResult.EntryTotal != 3 || hoursResult.SavedTotal != 2 {
		t.Errorf("fallback saved total should sum entries, entry %v saved %v", hoursResult.EntryTotal, hoursResult.SavedTotal)
	}
	if len(hoursResult.Days) != 1 || hoursResult.Days[0].Difference != -1 {
		t.Errorf("hours diff days = %+v", hoursResult.Days)
	}

	notesSaved := SavedReport{
		TotalHours: 2,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Notes: "saved words", Hours: 2},
		},
	}
	notesResult := AuditEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "Internal - K8s course", Hours: 2, Notes: "entry words"},
	}, testMappings(), notesSaved, "2026-12-05")
	if notesResult.Matched || len(notesResult.FieldDifferences) != 1 || len(notesResult.HoursDifferences) != 0 {
		t.Fatalf("notes diff audit = %+v", notesResult)
	}
	field := notesResult.FieldDifferences[0]
	if field.EntryNotes != "entry words" || field.SavedNotes != "saved words" || field.JiraID != "" {
		t.Errorf("field difference = %+v", field)
	}
	text := FormatAuditResult(notesResult, &notesSaved)
	for _, want := range []string{"Notes differ:", `entries "entry words" vs saved "saved words"`, "(no JIRA ID)"} {
		if !strings.Contains(text, want) {
			t.Errorf("notes audit format missing %q:\n%s", want, text)
		}
	}

	// Notes that differ only in case, spacing, or punctuation do not diff.
	quietSaved := SavedReport{
		TotalHours: 2,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Notes: "k8s course", Hours: 2},
		},
	}
	quiet := AuditEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "Internal - K8s course", Hours: 2, Notes: "K8s   course!"},
	}, testMappings(), quietSaved, "2026-12-05")
	if !quiet.Matched || len(quiet.FieldDifferences) != 0 {
		t.Errorf("normalized notes should match, got %+v", quiet)
	}
}

func TestDomainAuditEntryIssues(t *testing.T) {
	result := AuditEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 0},
		{Date: "2026-12-08", Label: "UNKNOWN-7", Hours: 2},
		{Date: "2026-12-09", Label: "UNKNOWN-8", Hours: 0},
		{Date: "2026-12-10", Label: "ACME-2180", Hours: 1},
	}, testMappings(), SavedReport{}, "2026-12-05")
	wantIssues := []string{
		"2026-12-07 ACME-1795: no hours.",
		"2026-12-08 UNKNOWN-7: no project/phase mapping.",
		"2026-12-09 UNKNOWN-8: no hours.",
	}
	if len(result.EntryIssues) != len(wantIssues) {
		t.Fatalf("entry issues = %v, want %v", result.EntryIssues, wantIssues)
	}
	for i, want := range wantIssues {
		if result.EntryIssues[i] != want {
			t.Errorf("issue %d = %q, want %q", i, result.EntryIssues[i], want)
		}
	}
	if result.Matched || result.EntryTotal != 1 || result.SavedTotal != 0 {
		t.Errorf("issues audit totals matched=%v entry=%v saved=%v", result.Matched, result.EntryTotal, result.SavedTotal)
	}
	if len(result.Missing) != 1 || result.Missing[0].Date != "2026-12-10" || len(result.Days) != 1 || result.Days[0].Difference != -1 {
		t.Errorf("issues audit missing/days = %+v %+v", result.Missing, result.Days)
	}
	text := FormatAuditResult(result, nil)
	for _, want := range append([]string{"Entry issues:"}, wantIssues...) {
		if !strings.Contains(text, want) {
			t.Errorf("issues format missing %q:\n%s", want, text)
		}
	}
}

func TestDomainAuditMondayPeriodAndFormat(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-13", Label: "ACME-1795", Hours: 9},
		{Date: "2026-12-14", Label: "ACME-1795", Hours: 2},
		{Date: "2026-12-20", Label: "ACME-1795", Hours: 3},
		{Date: "2026-12-21", Label: "ACME-1795", Hours: 9},
	}
	saved := SavedReport{
		TimesheetID: strPtr("900001"), Status: strPtr("Submitted"), TotalHours: 5,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-14"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795", Hours: 2},
			{Date: strPtr("2026-12-20"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795", Hours: 3},
		},
	}
	result := AuditEntries(entries, testMappings(), saved, "2026-12-14")
	if !result.Matched || result.WeekEnd != "2026-12-20" || result.EntryTotal != 5 || result.SavedTotal != 5 {
		t.Fatalf("Monday period audit = %+v", result)
	}
	if len(result.Days) != 2 || result.Days[0].Date != "2026-12-14" || result.Days[1].Date != "2026-12-20" {
		t.Errorf("Monday period days = %+v", result.Days)
	}
	text := FormatAuditResult(result, &saved)
	for _, want := range []string{
		"Audit week Mon 14 Dec - Sun 20 Dec",
		"timesheet 900001",
		"Entries total: 5h",
		"Saved total: 5h",
		"| Mon 14 Dec | 2h | 2h | 0 |",
		"Result: saved timesheet matches the supplied entries (hours, projects/phases, JIRA IDs, notes).",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("matched audit format missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Saved entries (") {
		t.Errorf("matched audit should return before the saved entries table:\n%s", text)
	}

	richSaved := SavedReport{
		TimesheetID: strPtr("900002"), Status: strPtr("Open"), TotalHours: 99,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-14"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795", Hours: 5},
			{Date: strPtr("2026-12-15"), ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Hours: 1},
			{Date: strPtr("2026-12-17"), ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", JiraID: "ACME-2180", Hours: 1},
			{Date: nil, ClientProject: "NilProj", Phase: "NilPhase", Hours: 7},
		},
	}
	rich := AuditEntries([]TimeEntryInput{
		{Date: "2026-12-14", Label: "ACME-1795", Hours: 2},
		{Date: "2026-12-16", Label: "Internal - K8s course", Hours: 4},
		{Date: "2026-12-17", Label: "ACME-2180", Hours: 1},
	}, testMappings(), richSaved, "2026-12-14")
	if rich.SavedTotal != 99 {
		t.Errorf("explicit saved TotalHours should win over the entry sum, got %v", rich.SavedTotal)
	}
	if len(rich.Days) != 4 {
		t.Fatalf("rich audit days = %+v, dateless saved row must not add a day", rich.Days)
	}
	richText := FormatAuditResult(rich, &richSaved)
	for _, want := range []string{
		"| Mon 14 Dec | 2h | 5h | +3h |",
		"| Tue 15 Dec | 0h | 1h | +1h |",
		"| Wed 16 Dec | 4h | 0h | -4h |",
		"| Thu 17 Dec | 1h | 1h | 0 |",
		"Hours differ:",
		"entries 2h vs saved 5h",
		"In entries but missing in saved timesheet:",
		"In saved timesheet but not in entries:",
		"Saved entries (4):",
		"| ? | NilProj | NilPhase |",
	} {
		if !strings.Contains(richText, want) {
			t.Errorf("rich audit format missing %q:\n%s", want, richText)
		}
	}
}

func TestDomainAuditNormalizeHelpers(t *testing.T) {
	phaseCases := []struct{ in, want string }{
		{"4: Platform Engineer", "platform engineer"},
		{"4. Platform Engineer", "platform engineer"},
		{"12.5: Foo Bar", "foo bar"},
		{"11.0: Internal activities", "internal activities"},
		{"4 Platform Engineer", "platform engineer"},
		{" 3) Baz", "baz"},
		{"  4: Platform Engineer", "platform engineer"},
		{"Platform Engineer", "platform engineer"},
		{"Phase 4 stuff", "phase 4 stuff"},
	}
	for _, tc := range phaseCases {
		if got := normalizePhase(tc.in); got != tc.want {
			t.Errorf("normalizePhase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	jiraCases := []struct{ in, want string }{
		{" acme-1795  extra ", "ACME-1795 EXTRA"},
		{"", ""},
		{"acme-1", "ACME-1"},
	}
	for _, tc := range jiraCases {
		if got := normalizeJira(tc.in); got != tc.want {
			t.Errorf("normalizeJira(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if key := auditSlotKey("2026-12-07", "Acme : Acme", "4: Platform Engineer", "acme-1"); key != "2026-12-07|acme acme|platform engineer|ACME-1" {
		t.Errorf("auditSlotKey = %q", key)
	}
}

func TestDomainParsedEntriesGrouping(t *testing.T) {
	parsed := ParsedEntriesFromEntries([]TimeEntryInput{
		{Date: "2026-12-14", Label: "ACME-1795 platform work", Hours: 2, Done: domainBoolPtr(false)},
		{Date: "2026-12-07", Label: "Internal - K8s course", Hours: 1.5, Description: "  Explicit desc "},
		{Date: "2026-12-07", Label: "platform work", JiraID: "ACME-9", Hours: 3},
		{Date: "2026-12-09", Label: "ACME-42 fix", Hours: 0},
	})
	if len(parsed.Weeks) != 1 || parsed.Warnings == nil || len(parsed.Warnings) != 0 {
		t.Fatalf("parsed = %+v", parsed)
	}
	week := parsed.Weeks[0]
	if week.Start != "2026-12-07" || week.End != "2026-12-14" || len(week.Days) != 3 {
		t.Fatalf("week span = %s..%s with %d days, want 2026-12-07..2026-12-14 with 3", week.Start, week.End, len(week.Days))
	}
	wantDates := []string{"2026-12-07", "2026-12-09", "2026-12-14"}
	for i, want := range wantDates {
		if week.Days[i].Date != want {
			t.Errorf("day %d = %s, want %s", i, week.Days[i].Date, want)
		}
	}
	byLabel := map[string]SourceEntry{}
	for _, day := range week.Days {
		for _, e := range day.Entries {
			byLabel[e.Label] = e
		}
	}
	internal := byLabel["Internal - K8s course"]
	if !internal.Done || internal.JiraKey != nil || internal.Description != "Explicit desc" || internal.Hours == nil || *internal.Hours != 1.5 {
		t.Errorf("internal source entry = %+v", internal)
	}
	// The jiraId field alone does not populate the parsed JiraKey: parsing
	// extracts the key from the label only.
	plain := byLabel["platform work"]
	if plain.JiraKey != nil || plain.Description != "platform work" || !plain.Done {
		t.Errorf("plain source entry = %+v", plain)
	}
	fix := byLabel["ACME-42 fix"]
	if fix.JiraKey == nil || *fix.JiraKey != "ACME-42" || fix.Description != "fix" {
		t.Errorf("fix source entry = %+v jira %v", fix, fix.JiraKey)
	}
	if fix.Hours == nil || *fix.Hours != 0 {
		t.Errorf("zero hours should stay a non-nil pointer in parsed entries, got %v", fix.Hours)
	}
	platform := byLabel["ACME-1795 platform work"]
	if platform.JiraKey == nil || *platform.JiraKey != "ACME-1795" || platform.Description != "platform work" || platform.Done {
		t.Errorf("platform source entry = %+v", platform)
	}

	empty := ParsedEntriesFromEntries(nil)
	if len(empty.Weeks) != 1 || empty.Weeks[0].Start != empty.Weeks[0].End || !isValidISODate(empty.Weeks[0].Start) {
		t.Errorf("empty parsed = %+v, want one zero-day week on a single valid date", empty)
	}
	if empty.Weeks[0].Days == nil || len(empty.Weeks[0].Days) != 0 || len(empty.Warnings) != 0 {
		t.Errorf("empty parsed days/warnings = %+v", empty)
	}
}

func TestDomainGetDaysForSiteWeekSweep(t *testing.T) {
	dates := []string{"2026-12-12", "2026-12-13", "2026-12-14", "2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21"}
	entries := make([]TimeEntryInput, 0, len(dates))
	for _, d := range dates {
		entries = append(entries, TimeEntryInput{Date: d, Label: "work", Hours: 1})
	}
	parsed := ParsedEntriesFromEntries(entries)
	cases := []struct {
		weekStart string
		want      []string
	}{
		{"2026-12-12", []string{"2026-12-12", "2026-12-13", "2026-12-14", "2026-12-18"}},
		{"2026-12-14", []string{"2026-12-14", "2026-12-18", "2026-12-19", "2026-12-20"}},
		{"2026-12-13", []string{"2026-12-13", "2026-12-14", "2026-12-18", "2026-12-19"}},
		{"bogus", nil},
	}
	for _, tc := range cases {
		got := GetDaysForSiteWeek(parsed, tc.weekStart)
		if len(got) != len(tc.want) {
			t.Errorf("GetDaysForSiteWeek(start %s) returned %d days, want %v", tc.weekStart, len(got), tc.want)
			continue
		}
		for i, want := range tc.want {
			if got[i].Date != want {
				t.Errorf("GetDaysForSiteWeek(start %s) day %d = %s, want %s", tc.weekStart, i, got[i].Date, want)
			}
		}
	}

	manual := ParsedEntries{Weeks: []EntryWeek{
		{Start: "2026-12-14", End: "2026-12-14", Days: []EntryDay{
			{Date: "2026-12-14", Entries: []SourceEntry{{Date: "2026-12-14", Label: "first"}}},
		}},
		{Start: "2026-12-14", End: "2026-12-15", Days: []EntryDay{
			{Date: "2026-12-15", Entries: []SourceEntry{{Date: "2026-12-15", Label: "middle"}}},
			{Date: "2026-12-14", Entries: []SourceEntry{{Date: "2026-12-14", Label: "second"}}},
		}},
	}}
	got := GetDaysForSiteWeek(manual, "2026-12-14")
	if len(got) != 2 || got[0].Date != "2026-12-14" || got[1].Date != "2026-12-15" {
		t.Fatalf("manual overlapping days = %+v", got)
	}
	if len(got[0].Entries) != 1 || got[0].Entries[0].Label != "second" {
		t.Errorf("later week should win for a duplicated date, got %+v", got[0])
	}
	if empty := GetDaysForSiteWeek(ParsedEntries{}, "2026-12-14"); empty == nil || len(empty) != 0 {
		t.Errorf("empty parsed days = %#v, want non-nil empty slice", empty)
	}
}

func TestDomainNormalizeTimeEntriesExtended(t *testing.T) {
	full := []any{map[string]any{
		"date": "2026-12-07", "label": "  ACME-1 work  ", "hours": 2.5,
		"jiraId": "ACME-1", "clientProject": "Acme : Acme", "phase": "Platform Engineer",
		"description": "desc", "notes": "note", "done": false,
	}}
	entries, err := NormalizeTimeEntries(full)
	if err != nil || len(entries) != 1 {
		t.Fatalf("full entry normalize = %v %v", entries, err)
	}
	e := entries[0]
	if e.Label != "ACME-1 work" || e.Hours != 2.5 || e.JiraID != "ACME-1" || e.ClientProject != "Acme : Acme" || e.Phase != "Platform Engineer" || e.Description != "desc" || e.Notes != "note" || e.Done == nil || *e.Done {
		t.Errorf("normalized full entry = %+v", e)
	}
	boundary, err := NormalizeTimeEntries([]any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 24.0}})
	if err != nil || len(boundary) != 1 || boundary[0].Hours != 24 {
		t.Errorf("24h boundary = %v %v", boundary, err)
	}
	nulls, err := NormalizeTimeEntries([]any{map[string]any{
		"date": "2026-12-07", "label": "X", "hours": 1.0,
		"jiraId": nil, "clientProject": nil, "phase": nil, "description": nil, "notes": nil,
	}})
	if err != nil || len(nulls) != 1 || nulls[0].JiraID != "" || nulls[0].Notes != "" {
		t.Errorf("null optional fields = %v %v", nulls, err)
	}
	if _, err := NormalizeTimeEntries(func() {}); err == nil {
		t.Error("unmarshalable input should error")
	}

	bad := []struct {
		name string
		in   any
		want string
	}{
		{"hours over 24", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 24.5}}, "at most 24"},
		{"hours missing", []any{map[string]any{"date": "2026-12-07", "label": "X"}}, "at most 24"},
		{"hours string", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": "2"}}, "at most 24"},
		{"hours negative", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": -1.0}}, "at most 24"},
		{"done not bool", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 1.0, "done": "yes"}}, `"done" must be a boolean`},
		{"jiraId not string", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 1.0, "jiraId": 7.0}}, `field "jiraId" must be a string`},
		{"phase not string", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 1.0, "phase": true}}, `field "phase" must be a string`},
		{"date not string", []any{map[string]any{"date": 20261207.0, "label": "X", "hours": 1.0}}, `field "date" must be a string`},
		{"entry not object", []any{42.0}, "must be an object"},
		{"empty object doc", map[string]any{}, "JSON array"},
		{"null doc", nil, "JSON array"},
	}
	for _, tc := range bad {
		if _, err := NormalizeTimeEntries(tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestDomainLoadSourceFileVariants(t *testing.T) {
	dir := t.TempDir()
	none := &AppConfig{SourceType: SourceNone, SourcePath: filepath.Join(dir, "missing.json")}
	loaded, err := LoadSource(none)
	if err != nil || loaded.Kind != "none" || loaded.Label != "direct entries (no file source configured)" || loaded.Entries != nil {
		t.Errorf("none source = %+v %v", loaded, err)
	}

	barePath := filepath.Join(dir, "bare.json")
	if err := os.WriteFile(barePath, []byte(`[{"date":"2026-12-07","label":"ACME-1","hours":2}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadSource(&AppConfig{SourceType: SourceJSON, SourcePath: barePath})
	if err != nil || loaded.Kind != "entries" || loaded.Label != barePath || len(loaded.Entries) != 1 || loaded.Entries[0].Label != "ACME-1" {
		t.Errorf("bare array source = %+v %v", loaded, err)
	}

	docPath := filepath.Join(dir, "doc.json")
	if err := os.WriteFile(docPath, []byte(`{"entries":[{"date":"2026-12-08","label":"ACME-2","hours":1.5,"done":false}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadSource(&AppConfig{SourceType: SourceJSON, SourcePath: docPath})
	if err != nil || len(loaded.Entries) != 1 || loaded.Entries[0].Done == nil || *loaded.Entries[0].Done {
		t.Errorf("doc source = %+v %v", loaded, err)
	}

	missingPath := filepath.Join(dir, "missing.json")
	if _, err := LoadSource(&AppConfig{SourceType: SourceJSON, SourcePath: missingPath}); err == nil || !strings.Contains(err.Error(), "entries source not found at "+missingPath) {
		t.Errorf("missing source error = %v", err)
	}
	badJSONPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badJSONPath, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSource(&AppConfig{SourceType: SourceJSON, SourcePath: badJSONPath}); err == nil || !strings.Contains(err.Error(), "is not valid JSON: "+badJSONPath) {
		t.Errorf("invalid JSON source error = %v", err)
	}
	badEntryPath := filepath.Join(dir, "bad-entry.json")
	if err := os.WriteFile(badEntryPath, []byte(`[{"date":"bad","label":"X","hours":1}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSource(&AppConfig{SourceType: SourceJSON, SourcePath: badEntryPath}); err == nil || !strings.Contains(err.Error(), `"date" is required`) {
		t.Errorf("invalid entry source error = %v", err)
	}
}

func TestDomainConfigPrecedence(t *testing.T) {
	t.Run("file only numeric week", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"sourceType":"json","sourcePath":"/tmp/from-file.json","weekStartsOn":2,"siteOrigin":"https://file.example"}`)
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.WeekStartsOn != 2 || cfg.SiteOrigin != "https://file.example" || cfg.SourceType != SourceJSON || cfg.SourcePath != "/tmp/from-file.json" {
			t.Errorf("file-only config = %+v", cfg)
		}
	})

	t.Run("env wins over file", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"sourceType":"none","sourcePath":"/tmp/from-file.json","weekStartsOn":"monday","siteOrigin":"https://file.example"}`)
		t.Setenv("SUITEPROJECTS_WEEK_START", "wed")
		t.Setenv("SUITEPROJECTS_SITE_ORIGIN", "https://env.example")
		t.Setenv("TIMESHEET_SOURCE_PATH", "/tmp/from-env.json")
		t.Setenv("TIMESHEET_SOURCE_TYPE", "json")
		t.Setenv("SUITEPROJECTS_MAPPINGS", filepath.Join(dir, "env-mappings.json"))
		t.Setenv("SUITEPROJECTS_LOGS", filepath.Join(dir, "env-logs"))
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.WeekStartsOn != 3 || cfg.SiteOrigin != "https://env.example" || cfg.SourcePath != "/tmp/from-env.json" || cfg.SourceType != SourceJSON {
			t.Errorf("env-over-file config = %+v", cfg)
		}
		if cfg.MappingsPath != filepath.Join(dir, "env-mappings.json") || cfg.LogsDir != filepath.Join(dir, "env-logs") {
			t.Errorf("env mappings/logs = %s %s", cfg.MappingsPath, cfg.LogsDir)
		}
	})

	t.Run("overrides win and week override ignored", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		other := t.TempDir()
		domainWriteRawConfig(t, dir, `{"sourceType":"none","sourcePath":"/tmp/from-file.json","weekStartsOn":"monday","siteOrigin":"https://file.example"}`)
		t.Setenv("SUITEPROJECTS_WEEK_START", "thu")
		t.Setenv("SUITEPROJECTS_SITE_ORIGIN", "https://env.example")
		t.Setenv("TIMESHEET_SOURCE_PATH", "/tmp/from-env.json")
		t.Setenv("TIMESHEET_SOURCE_TYPE", "json")
		t.Setenv("SUITEPROJECTS_MAPPINGS", filepath.Join(other, "env-mappings.json"))
		t.Setenv("SUITEPROJECTS_LOGS", filepath.Join(other, "env-logs"))
		cfg, err := loadConfig(&AppConfig{
			DataDir: dir, SourcePath: "/tmp/from-override.json", SourceType: SourceNone,
			SiteOrigin: "https://override.example", WeekStartsOn: 2,
			MappingsPath: filepath.Join(other, "override-mappings.json"), LogsDir: filepath.Join(other, "override-logs"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcePath != "/tmp/from-override.json" || cfg.SourceType != SourceNone || cfg.SiteOrigin != "https://override.example" {
			t.Errorf("override config = %+v", cfg)
		}
		if cfg.MappingsPath != filepath.Join(other, "override-mappings.json") || cfg.LogsDir != filepath.Join(other, "override-logs") {
			t.Errorf("override mappings/logs = %s %s", cfg.MappingsPath, cfg.LogsDir)
		}
		// loadConfig documents that WeekStartsOn overrides are not consulted:
		// the env value (Thursday) must win over the programmatic 2.
		if cfg.WeekStartsOn != 4 {
			t.Errorf("weekStartsOn = %d, want env Thursday 4", cfg.WeekStartsOn)
		}
	})

	t.Run("defaults and directories", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourceType != SourceNone || cfg.WeekStartsOn != 6 || cfg.SiteOrigin != "" {
			t.Errorf("defaults = %+v", cfg)
		}
		if cfg.SourcePath != filepath.Join(dir, "entries.json") || cfg.MappingsPath != filepath.Join(dir, "mappings.json") || cfg.LogsDir != filepath.Join(dir, "logs") || cfg.ConfigPath != filepath.Join(dir, "config.json") {
			t.Errorf("default paths = %+v", cfg)
		}
		for _, created := range []string{cfg.DataDir, cfg.LogsDir} {
			info, err := os.Stat(created)
			if err != nil || !info.IsDir() {
				t.Errorf("loadConfig should create dir %s: %v", created, err)
			}
		}
	})

	t.Run("invalid env week falls back to file", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"weekStartsOn":"tuesday"}`)
		for _, bad := range []string{"bogusday", "9", "-1"} {
			t.Setenv("SUITEPROJECTS_WEEK_START", bad)
			cfg, err := loadConfig(&AppConfig{DataDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.WeekStartsOn != 2 {
				t.Errorf("env week %q: got %d, want file Tuesday 2", bad, cfg.WeekStartsOn)
			}
		}
	})

	t.Run("env week zero is Sunday", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"weekStartsOn":"monday"}`)
		t.Setenv("SUITEPROJECTS_WEEK_START", "0")
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.WeekStartsOn != 0 {
			t.Errorf("env week 0 = %d, want Sunday 0", cfg.WeekStartsOn)
		}
	})
}

func TestDomainConfigSourceTypeInference(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		env     map[string]string
		over    SourceType
		want    SourceType
		wantOpt string // suffix the resolved SourcePath must have, or "" to skip
	}{
		{name: "nothing configured", want: SourceNone, wantOpt: "entries.json"},
		{name: "file path only infers json", file: `{"sourcePath":"/tmp/from-file.json"}`, want: SourceJSON, wantOpt: "from-file.json"},
		{name: "env path only infers json", env: map[string]string{"TIMESHEET_SOURCE_PATH": "/tmp/from-env.json"}, want: SourceJSON, wantOpt: "from-env.json"},
		{name: "file none beats file path", file: `{"sourceType":"none","sourcePath":"/tmp/from-file.json"}`, want: SourceNone, wantOpt: "from-file.json"},
		{name: "file bogus type without path is none", file: `{"sourceType":"bogus"}`, want: SourceNone},
		{name: "file bogus type with path is json", file: `{"sourceType":"bogus","sourcePath":"/tmp/from-file.json"}`, want: SourceJSON},
		{name: "env bogus type with path is json", env: map[string]string{"TIMESHEET_SOURCE_TYPE": "bogus", "TIMESHEET_SOURCE_PATH": "/tmp/from-env.json"}, want: SourceJSON},
		{name: "env none beats env path", env: map[string]string{"TIMESHEET_SOURCE_TYPE": "none", "TIMESHEET_SOURCE_PATH": "/tmp/from-env.json"}, want: SourceNone},
		{name: "env json without path uses default path", env: map[string]string{"TIMESHEET_SOURCE_TYPE": "json"}, want: SourceJSON, wantOpt: "entries.json"},
		{name: "override json beats file none", file: `{"sourceType":"none"}`, over: SourceJSON, want: SourceJSON},
		{name: "override none beats env json and path", env: map[string]string{"TIMESHEET_SOURCE_TYPE": "json", "TIMESHEET_SOURCE_PATH": "/tmp/from-env.json"}, over: SourceNone, want: SourceNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			domainClearConfigEnv(t)
			dir := t.TempDir()
			if tc.file != "" {
				domainWriteRawConfig(t, dir, tc.file)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg, err := loadConfig(&AppConfig{DataDir: dir, SourceType: tc.over})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.SourceType != tc.want {
				t.Errorf("sourceType = %s, want %s (config %+v)", cfg.SourceType, tc.want, cfg)
			}
			if tc.wantOpt != "" && !strings.HasSuffix(cfg.SourcePath, filepath.FromSlash(tc.wantOpt)) && cfg.SourcePath != tc.wantOpt {
				// Absolute case paths end with the suffix on every OS.
				if !strings.HasSuffix(cfg.SourcePath, tc.wantOpt) {
					t.Errorf("sourcePath = %s, want suffix %s", cfg.SourcePath, tc.wantOpt)
				}
			}
		})
	}
}

func TestDomainConfigLegacyKeysAndFileEdges(t *testing.T) {
	t.Run("legacy notePath in file", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"notePath":"/tmp/legacy.json"}`)
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcePath != "/tmp/legacy.json" || cfg.SourceType != SourceJSON {
			t.Errorf("legacy notePath config = %+v", cfg)
		}
	})
	t.Run("legacy env alias", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, `{"sourcePath":"/tmp/from-file.json"}`)
		t.Setenv("TIMESHEET_NOTE_PATH", "/tmp/from-legacy-env.json")
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcePath != "/tmp/from-legacy-env.json" {
			t.Errorf("legacy env alias should win over file, got %s", cfg.SourcePath)
		}
	})
	t.Run("primary env beats legacy alias", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		t.Setenv("TIMESHEET_SOURCE_PATH", "/tmp/from-env.json")
		t.Setenv("TIMESHEET_NOTE_PATH", "/tmp/from-legacy-env.json")
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcePath != "/tmp/from-env.json" {
			t.Errorf("primary env should win, got %s", cfg.SourcePath)
		}
	})
	t.Run("invalid json file", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		path := domainWriteRawConfig(t, dir, "{")
		if _, err := loadConfig(&AppConfig{DataDir: dir}); err == nil || !strings.Contains(err.Error(), "config file is not valid JSON: "+path) {
			t.Errorf("invalid config error = %v", err)
		}
	})
	t.Run("blank file and bool week", func(t *testing.T) {
		domainClearConfigEnv(t)
		dir := t.TempDir()
		domainWriteRawConfig(t, dir, " \n")
		cfg, err := loadConfig(&AppConfig{DataDir: dir})
		if err != nil || cfg.WeekStartsOn != 6 || cfg.SourceType != SourceNone {
			t.Errorf("blank config = %+v %v", cfg, err)
		}
		domainWriteRawConfig(t, dir, `{"weekStartsOn":true}`)
		cfg, err = loadConfig(&AppConfig{DataDir: dir})
		if err != nil || cfg.WeekStartsOn != 6 {
			t.Errorf("bool week config = %+v %v, want Saturday default", cfg, err)
		}
	})
	t.Run("missing file read", func(t *testing.T) {
		got, err := readFileConfig(filepath.Join(t.TempDir(), "absent.json"))
		if err != nil || got.SourcePath != "" || got.SourceType != "" {
			t.Errorf("missing readFileConfig = %+v %v", got, err)
		}
	})
	t.Run("write preserves fields and clears legacy key", func(t *testing.T) {
		dir := t.TempDir()
		path := domainWriteRawConfig(t, dir, `{"notePath":"/tmp/legacy.json","sourcePath":"/tmp/keep.json","sourceType":"json","weekStartsOn":3,"siteOrigin":"https://old.example"}`)
		next, err := writeConfigFile(path, FileConfig{SiteOrigin: "https://new.example"})
		if err != nil {
			t.Fatal(err)
		}
		if next.NotePath != "" || next.SourcePath != "/tmp/keep.json" || next.SourceType != "json" || next.SiteOrigin != "https://new.example" {
			t.Errorf("patched config = %+v", next)
		}
		if got, ok := parseWeekStartsOn(next.WeekStartsOn); !ok || got != 3 {
			t.Errorf("patched week = %v %v, want Wednesday preserved", next.WeekStartsOn, ok)
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "notePath") {
			t.Errorf("written config should not persist notePath: %s %v", data, err)
		}
		nested := filepath.Join(dir, "deep", "deeper", "config.json")
		if _, err := writeConfigFile(nested, FileConfig{SourceType: "json", SourcePath: "/tmp/nested.json"}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(nested); err != nil {
			t.Errorf("nested config not created: %v", err)
		}
	})
}

func TestDomainParseWeekStartsOnExtended(t *testing.T) {
	cases := []struct {
		in   any
		want int
		ok   bool
	}{
		{"sun", 0, true}, {"Sunday", 0, true}, {" SUNDAY ", 0, true},
		{"mon", 1, true}, {"monday", 1, true}, {"Mon", 1, true},
		{"tue", 2, true}, {"tuesday", 2, true},
		{"wed", 3, true}, {"wednesday", 3, true},
		{"thu", 4, true}, {"thursday", 4, true},
		{"fri", 5, true}, {"friday", 5, true},
		{"sat", 6, true}, {"saturday", 6, true},
		{"0", 0, true}, {"3", 3, true}, {"6", 6, true}, {" 2 ", 2, true},
		{float64(0), 0, true}, {float64(3), 3, true}, {float64(6), 6, true},
		{"7", 0, false}, {"-1", 0, false}, {"mondayy", 0, false}, {"", 0, false},
		{nil, 0, false}, {float64(3.5), 0, false}, {float64(-1), 0, false}, {float64(7), 0, false},
		{int(2), 0, false}, {true, 0, false},
	}
	for _, tc := range cases {
		got, ok := parseWeekStartsOn(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseWeekStartsOn(%#v) = %d, %v, want %d, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	wantNames := []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	for day, want := range wantNames {
		if got := weekStartName(day); got != want {
			t.Errorf("weekStartName(%d) = %q, want %q", day, got, want)
		}
	}
	for _, day := range []int{-1, 7, 100} {
		if got := weekStartName(day); got != "saturday" {
			t.Errorf("weekStartName(%d) = %q, want saturday fallback", day, got)
		}
	}
}

func TestDomainExpandPathVariants(t *testing.T) {
	home, _ := os.UserHomeDir()
	t.Setenv("DOMAIN_ENTRIES_DIR", "/tmp/domain-entries")
	cases := []struct{ in, want string }{
		{"~", home},
		{"~/a/b.json", filepath.Join(home, "a/b.json")},
		{"~\\a.json", filepath.Join(home, "a.json")},
		{"  ~/a.json  ", filepath.Join(home, "a.json")},
		{"$DOMAIN_ENTRIES_DIR/x.json", "/tmp/domain-entries/x.json"},
		{"%DOMAIN_ENTRIES_DIR%/x.json", "/tmp/domain-entries/x.json"},
		{"pre$DOMAIN_ENTRIES_DIR/post", "pre/tmp/domain-entries/post"},
		{"$DOMAIN_UNSET_VAR_XYZ/a", "/a"},
		{"%DOMAIN_UNSET_VAR_XYZ%/a", "/a"},
		{"%UNCLOSED/a", "%UNCLOSED/a"},
		{"$", "$"},
		{"$9abc", ""},
		{"%%", "%%"},
		{"~other/a", "~other/a"},
		{"/plain/path.json", "/plain/path.json"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := expandPath(tc.in); got != tc.want {
			t.Errorf("expandPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDomainEnvOrAndPorts(t *testing.T) {
	t.Setenv("DOMAIN_ENV_OR_KEY", "value")
	if got := envOr("DOMAIN_ENV_OR_KEY", "fallback"); got != "value" {
		t.Errorf("envOr set key = %q", got)
	}
	t.Setenv("DOMAIN_ENV_OR_KEY", "")
	if got := envOr("DOMAIN_ENV_OR_KEY", "fallback"); got != "fallback" {
		t.Errorf("envOr empty key = %q, want fallback", got)
	}

	bridgeCases := []struct {
		env  string
		want int
	}{
		{"", 37421}, {"0", 37421}, {"-1", 37421}, {"abc", 37421}, {" 123", 37421}, {"40001", 40001},
	}
	for _, tc := range bridgeCases {
		t.Setenv("SUITEPROJECTS_BRIDGE_PORT", tc.env)
		if got := bridgePort(); got != tc.want {
			t.Errorf("bridgePort env %q = %d, want %d", tc.env, got, tc.want)
		}
	}
	daemonCases := []struct {
		env  string
		want int
	}{
		{"", 37422}, {"0", 37422}, {"-5", 37422}, {"bogus", 37422}, {"40002", 40002},
	}
	for _, tc := range daemonCases {
		t.Setenv("SUITEPROJECTS_DAEMON_PORT", tc.env)
		if got := daemonPort(); got != tc.want {
			t.Errorf("daemonPort env %q = %d, want %d", tc.env, got, tc.want)
		}
	}
}

func TestDomainFormatHistoryList(t *testing.T) {
	empty := FormatHistoryList(HistoryListResult{Status: "submitted"})
	if !strings.Contains(empty, "Timesheets (submitted)") || !strings.Contains(empty, "0 row(s)") {
		t.Errorf("empty history list = %q", empty)
	}
	if strings.Contains(empty, "| Week start |") {
		t.Errorf("empty history list should have no table:\n%s", empty)
	}

	from := "2026-12-05"
	to := "2026-12-11"
	full := FormatHistoryList(HistoryListResult{
		From: &from, To: &to, Status: "submitted",
		Rows: []HistoryListRow{
			{TimesheetID: "111", PeriodStart: "2026-12-05", PeriodEnd: "2026-12-11", Status: "Submitted", TotalHours: 7.5, Title: "Week|One\nSub"},
			{TimesheetID: "112", PeriodStart: "2026-11-28", PeriodEnd: "2026-12-04", Status: "Submitted", TotalHours: 8},
		},
	})
	for _, want := range []string{
		"Timesheets (submitted",
		"2026-12-05", "2026-12-11", "2 row(s)",
		"| Week start | Week end | Status | Hours | ID | Title |",
		"| 2026-12-05 | 2026-12-11 | Submitted | 7.5h | 111 |",
		`Week\|One Sub`,
		"| 2026-11-28 | 2026-12-04 | Submitted | 8h | 112 |",
	} {
		if !strings.Contains(full, want) {
			t.Errorf("history list missing %q:\n%s", want, full)
		}
	}

	onlyFrom := FormatHistoryList(HistoryListResult{From: &from, Status: "open"})
	if !strings.Contains(onlyFrom, "2026-12-05") || !strings.Contains(onlyFrom, "Timesheets (open") {
		t.Errorf("only-from history list = %q", onlyFrom)
	}
	onlyTo := FormatHistoryList(HistoryListResult{To: &to, Status: "open"})
	if !strings.Contains(onlyTo, "2026-12-11") {
		t.Errorf("only-to history list = %q", onlyTo)
	}
}

func TestDomainFormatSavedReport(t *testing.T) {
	minimal := FormatSavedReport(SavedReport{})
	for _, want := range []string{"Timesheet ?", "period ?", "0h", "No entries."} {
		if !strings.Contains(minimal, want) {
			t.Errorf("minimal saved report missing %q: %q", want, minimal)
		}
	}
	if strings.Contains(minimal, "| Date |") {
		t.Errorf("report without entries should have no table:\n%s", minimal)
	}

	startOnly := FormatSavedReport(SavedReport{PeriodStart: strPtr("2026-12-05")})
	if !strings.Contains(startOnly, "2026-12-05") || strings.Contains(startOnly, "period ?") {
		t.Errorf("start-only saved report = %q", startOnly)
	}

	report := SavedReport{
		TimesheetID: strPtr("451604"), PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Submitted"), TotalHours: 6.5,
		Parts: []SavedReportPart{
			{TimesheetID: strPtr("111"), Status: strPtr("Submitted"), TotalHours: 4},
			{TimesheetID: strPtr("222"), Status: strPtr("Open"), TotalHours: 2.5},
		},
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-09"), ClientProject: "Globex : Globex - Internal", Phase: "Internal|activities", Notes: "n", Hours: 1.5},
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 2},
			{Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 3},
			{Date: nil, ClientProject: "NilProj", Phase: "NilPhase", Hours: 4},
		},
	}
	text := FormatSavedReport(report)
	for _, want := range []string{
		"Timesheet 451604",
		"2026-12-05", "2026-12-11", "Submitted", "6.5h",
		"Parts:",
		"111 (Submitted, 4h)",
		"222 (Open, 2.5h)",
		"Wed 9 Dec",
		"Mon 7 Dec",
		`Internal\|activities`,
		"| ? | NilProj | NilPhase |",
		"Day totals:",
		"Wed 9 Dec 1.5h",
		"Mon 7 Dec 5h",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("saved report missing %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "Wed 9 Dec 1.5h") > strings.Index(text, "Mon 7 Dec 5h") {
		t.Errorf("day totals should keep first-appearance order:\n%s", text)
	}
	onePart := report
	onePart.Parts = report.Parts[:1]
	onePart.Entries = nil
	onePartText := FormatSavedReport(onePart)
	if strings.Contains(onePartText, "Parts:") || !strings.Contains(onePartText, "No entries.") {
		t.Errorf("single-part empty report = %q", onePartText)
	}

	nilParts := FormatSavedReport(SavedReport{
		Parts: []SavedReportPart{{}, {}},
	})
	if !strings.Contains(nilParts, "Parts: ? (?, 0h)") {
		t.Errorf("nil part fields report = %q", nilParts)
	}
}

func TestDomainFormatHistorySearch(t *testing.T) {
	none := FormatHistorySearch(HistorySearchResult{Query: "ACME", Scanned: 3})
	if !strings.Contains(none, `Search "ACME"`) || !strings.Contains(none, "3 saved timesheet(s)") || !strings.Contains(none, "0 match(es)") {
		t.Errorf("empty search = %q", none)
	}
	if strings.Contains(none, "Skipped") || strings.Contains(none, "| Week start |") {
		t.Errorf("empty search should have no skipped line or table:\n%s", none)
	}

	skipped := FormatHistorySearch(HistorySearchResult{Query: "ACME", Scanned: 3, SkippedOpen: 2})
	if !strings.Contains(skipped, "Skipped 2 open/not-saved timesheet(s) in range (only saved reports are searched).") {
		t.Errorf("skipped search = %q", skipped)
	}

	withMatches := FormatHistorySearch(HistorySearchResult{
		Query: "neo", Scanned: 2, SkippedOpen: 0,
		Matches: []HistorySearchMatch{
			{WeekStart: "2026-12-05", Status: "Submitted", Date: strPtr("2026-12-07"), ClientProject: "Acme : Acme", Phase: "Phase|One", JiraID: "ACME-1", Notes: "n", Hours: 2.5},
			{WeekStart: "2026-12-12", Status: "Submitted", Date: nil, ClientProject: "Globex", Phase: "Internal", Hours: 1},
		},
	})
	for _, want := range []string{
		`Search "neo"`,
		"2 saved timesheet(s)",
		"2 match(es)",
		"| Week start | Status | Date | Client : Project | Phase | JIRA ID | Notes | Hours |",
		"Mon 7 Dec",
		`Phase\|One`,
		"| ? | Globex | Internal |",
		"2.5h",
	} {
		if !strings.Contains(withMatches, want) {
			t.Errorf("search with matches missing %q:\n%s", want, withMatches)
		}
	}
	if strings.Contains(withMatches, "open/not-saved") {
		t.Errorf("skipped line should be absent when SkippedOpen is 0:\n%s", withMatches)
	}
}

func TestDomainDaemonNeedsReplacement(t *testing.T) {
	cases := []struct {
		name   string
		daemon string
		own    string
		want   bool
	}{
		{"equal", "0.3.10", "0.3.10", false},
		{"older patch", "0.3.9", "0.3.10", true},
		{"older minor", "0.2.99", "0.3.10", true},
		{"older major", "0.9.9", "1.0.0", true},
		{"newer patch", "0.3.11", "0.3.10", false},
		{"newer minor", "0.4.0", "0.3.10", false},
		{"newer major", "1.0.0", "0.3.10", false},
		{"empty daemon version", "", "0.3.10", true},
		{"whitespace daemon version", "   ", "0.3.10", true},
		{"malformed daemon version", "bogus", "0.3.10", true},
		{"malformed daemon component", "0.3.x", "0.3.10", true},
		{"malformed equal versions", "dev", "dev", false},
		{"malformed daemon newer looking suffix", "0.3.11-beta", "0.3.10", true},
		{"padded equal", "0.3", "0.3.0", false},
		{"padded daemon newer", "0.3.1", "0.3", false},
		{"padded daemon older", "0.3", "0.3.1", true},
		{"v prefix older", "v0.3.9", "0.3.10", true},
		{"v prefix newer", "v0.3.11", "0.3.10", false},
		{"v prefix equal numerically", "v0.3.10", "0.3.10", false},
		{"surrounding spaces older", " 0.3.9 ", "0.3.10", true},
		{"empty own version", "0.3.10", "", true},
		{"both empty", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := daemonNeedsReplacement(tc.daemon, tc.own); got != tc.want {
				t.Errorf("daemonNeedsReplacement(%q, %q) = %v, want %v", tc.daemon, tc.own, got, tc.want)
			}
		})
	}

	compareCases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"0.3.10", "0.3.10", 0, true},
		{"0.3.9", "0.3.10", -1, true},
		{"0.3.11", "0.3.10", 1, true},
		{"0.3", "0.3.0", 0, true},
		{"bogus", "0.3.10", 0, false},
		{"0.3.10", "", 0, false},
	}
	for _, tc := range compareCases {
		got, ok := compareDottedVersions(tc.a, tc.b)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("compareDottedVersions(%q, %q) = %d, %v, want %d, %v", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}
