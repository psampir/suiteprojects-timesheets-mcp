package app

// TimeEntryInput is supplied directly by the caller (MCP tool argument,
// CLI --stdin/--entries-file, or a JSON source file). This is the primary,
// file-less workflow: the agent collects entries however the user works
// (dictated in chat, extracted from a calendar/notes/other app) and passes
// them normalized to this shape.
type TimeEntryInput struct {
	Date          string  `json:"date"`
	Label         string  `json:"label"`
	Hours         float64 `json:"hours"`
	JiraID        string  `json:"jiraId,omitempty"`
	ClientProject string  `json:"clientProject,omitempty"`
	Phase         string  `json:"phase,omitempty"`
	Description   string  `json:"description,omitempty"`
	Notes         string  `json:"notes,omitempty"`
	Done          *bool   `json:"done,omitempty"`
}

type SourceEntry struct {
	Date        string
	Hours       *float64
	Done        bool
	Label       string
	JiraKey     *string
	Description string
}

type EntryDay struct {
	Date    string
	Entries []SourceEntry
}

type EntryWeek struct {
	Start string
	End   string
	Days  []EntryDay
}

type ParsedEntries struct {
	Weeks    []EntryWeek
	Warnings []string
}

type Mapping struct {
	Label         string `json:"label"`
	ClientProject string `json:"clientProject"`
	Phase         string `json:"phase"`
	JiraID        string `json:"jiraId"`
	Notes         string `json:"notes,omitempty"`
	Source        string `json:"source,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type MappingFile struct {
	Version  int       `json:"version"`
	Mappings []Mapping `json:"mappings"`
}

type PlannedEntry struct {
	Date          string   `json:"date"`
	Hours         *float64 `json:"hours"`
	Done          bool     `json:"done"`
	Label         string   `json:"label"`
	JiraKey       *string  `json:"jiraKey"`
	Description   string   `json:"description"`
	ClientProject *string  `json:"clientProject"`
	Phase         *string  `json:"phase"`
	JiraID        *string  `json:"jiraId"`
	Notes         string   `json:"notes"`
	Status        string   `json:"status"`
	Existing      bool     `json:"existing,omitempty"`
	Conflict      *string  `json:"conflict,omitempty"`
	Warnings      []string `json:"warnings"`
}

type TimesheetEntry struct {
	Date          *string `json:"date"`
	ClientProject string  `json:"clientProject"`
	Phase         string  `json:"phase"`
	Hours         float64 `json:"hours"`
	Row           int     `json:"row,omitempty"`
	JiraID        string  `json:"jiraId,omitempty"`
	Notes         string  `json:"notes,omitempty"`
}

type TimesheetInfo struct {
	TimesheetID *string          `json:"timesheetId"`
	PeriodStart *string          `json:"periodStart"`
	PeriodEnd   *string          `json:"periodEnd"`
	Status      *string          `json:"status"`
	TotalHours  float64          `json:"totalHours"`
	Found       bool             `json:"found"`
	PageKind    string           `json:"pageKind,omitempty"`
	OpenWeeks   []OpenWeek       `json:"openWeeks,omitempty"`
	URL         string           `json:"url"`
	Entries     []TimesheetEntry `json:"entries"`
}

// OpenWeek is one open timesheet parsed from the timesheets list page.
type OpenWeek struct {
	TimesheetID string  `json:"timesheetId"`
	Start       string  `json:"start"`
	End         string  `json:"end"`
	Hours       float64 `json:"hours"`
	Title       string  `json:"title"`
	URL         string  `json:"url"`
}

type PreviewDayTotal struct {
	Planned  float64  `json:"planned"`
	Declared *float64 `json:"declared"`
}

type PreviewTotals struct {
	Planned  float64                    `json:"planned"`
	Existing float64                    `json:"existing"`
	Days     map[string]PreviewDayTotal `json:"days"`
}

type PreviewResult struct {
	WeekStart   string         `json:"weekStart"`
	WeekEnd     string         `json:"weekEnd"`
	SourceWeeks []string       `json:"sourceWeeks"`
	Timesheet   *TimesheetInfo `json:"timesheet"`
	Entries     []PlannedEntry `json:"entries"`
	Warnings    []string       `json:"warnings"`
	Totals      PreviewTotals  `json:"totals"`
}

type HistoryListRow struct {
	TimesheetID string  `json:"timesheetId"`
	PeriodStart string  `json:"start"`
	PeriodEnd   string  `json:"end"`
	Status      string  `json:"status"`
	TotalHours  float64 `json:"hours"`
	Title       string  `json:"title"`
	User        string  `json:"user"`
	URL         string  `json:"url"`
}

type HistoryListResult struct {
	From   *string          `json:"from"`
	To     *string          `json:"to"`
	Status string           `json:"status"`
	Rows   []HistoryListRow `json:"rows"`
}

type SavedReportEntry struct {
	Date          *string `json:"date"`
	Client        string  `json:"client"`
	Project       string  `json:"project"`
	ClientProject string  `json:"clientProject"`
	PhaseGroup    string  `json:"phaseGroup"`
	Phase         string  `json:"phase"`
	JiraID        string  `json:"jiraId"`
	Availability  string  `json:"availability"`
	Description   string  `json:"description"`
	Notes         string  `json:"notes"`
	Overtime      string  `json:"overtime"`
	Hours         float64 `json:"hours"`
}

type SavedReportPart struct {
	TimesheetID *string `json:"timesheetId"`
	Status      *string `json:"status"`
	TotalHours  float64 `json:"totalHours"`
	Title       string  `json:"title"`
}

type SavedReport struct {
	URL         string             `json:"url"`
	TimesheetID *string            `json:"timesheetId"`
	PeriodStart *string            `json:"periodStart"`
	PeriodEnd   *string            `json:"periodEnd"`
	Status      *string            `json:"status"`
	TotalHours  float64            `json:"totalHours"`
	Entries     []SavedReportEntry `json:"entries"`
	Parts       []SavedReportPart  `json:"parts,omitempty"`
}

type HistorySearchMatch struct {
	WeekStart     string  `json:"weekStart"`
	TimesheetID   string  `json:"timesheetId"`
	Status        string  `json:"status"`
	Date          *string `json:"date"`
	ClientProject string  `json:"clientProject"`
	Phase         string  `json:"phase"`
	JiraID        string  `json:"jiraId"`
	Description   string  `json:"description"`
	Notes         string  `json:"notes"`
	Hours         float64 `json:"hours"`
}

type HistorySearchResult struct {
	Query       string               `json:"query"`
	Scanned     int                  `json:"scanned"`
	SkippedOpen int                  `json:"skippedOpen"`
	Matches     []HistorySearchMatch `json:"matches"`
}

func strPtr(s string) *string { return &s }

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func strOr(s *string, fallback string) string {
	if s == nil {
		return fallback
	}
	return *s
}

func floatPtr(f float64) *float64 { return &f }
