package app

import (
	"strings"
	"testing"
)

func testMappings() MappingFile {
	return MappingFile{Version: 1, Mappings: []Mapping{
		{Label: "ACME-1795", ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795"},
		{Label: "ACME-2180", ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", JiraID: "ACME-2180"},
		{Label: "ACME-2239", ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", JiraID: "ACME-2239"},
		{Label: "Internal - K8s course", ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", JiraID: "", Notes: "K8s course"},
	}}
}

func TestDirectEntriesResolveAndExplicitOverride(t *testing.T) {
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 3},
		{Date: "2026-12-07", Label: "any alias", Hours: 1, ClientProject: "Globex : Globex - Internal", Phase: "Internal activities"},
		{Date: "2026-12-07", Label: "UNKNOWN-1", Hours: 2},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6, RequireDone: true})

	if len(preview.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(preview.Entries))
	}
	byLabel := map[string]PlannedEntry{}
	for _, e := range preview.Entries {
		byLabel[e.Label] = e
	}
	if e := byLabel["ACME-1795"]; e.Status != "ready" || strVal(e.ClientProject) != "Acme : Acme - Platform 2026" {
		t.Errorf("ACME-1795 not resolved via mapping: %+v", e)
	}
	if e := byLabel["any alias"]; e.Status != "ready" || strVal(e.ClientProject) != "Globex : Globex - Internal" {
		t.Errorf("explicit-field entry not resolved: %+v", e)
	}
	if e := byLabel["UNKNOWN-1"]; e.Status != "unmapped" {
		t.Errorf("UNKNOWN-1 should be unmapped, got %s", e.Status)
	}
	if preview.Totals.Planned != 6 {
		t.Errorf("expected planned 6, got %v", preview.Totals.Planned)
	}
}

func TestExplicitProjectPhaseWinsOverMapping(t *testing.T) {
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 1, ClientProject: "Other : Other - Project", Phase: "Other phase"},
	}, testMappings(), PreviewOptions{WeekStart: "2026-12-05", WeekStartsOn: 6})
	if strVal(preview.Entries[0].ClientProject) != "Other : Other - Project" || strVal(preview.Entries[0].Phase) != "Other phase" {
		t.Errorf("explicit fields should win, got %+v", preview.Entries[0])
	}
}

func TestWeekStartSaturdayDefaultAndMonday(t *testing.T) {
	// 2026-11-24 is a Tuesday; its Saturday-start week begins 2026-11-21.
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-11-24", Label: "ACME-1795", Hours: 2},
	}, testMappings(), PreviewOptions{WeekStartsOn: 6})
	if preview.WeekStart != "2026-11-21" {
		t.Errorf("expected Saturday week 2026-11-21, got %s", preview.WeekStart)
	}

	// 2026-12-07 is a Monday; with weekStartsOn=1 it starts its own week.
	preview = BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 2},
	}, testMappings(), PreviewOptions{WeekStartsOn: 1})
	if preview.WeekStart != "2026-12-07" {
		t.Errorf("expected Monday week 2026-12-07, got %s", preview.WeekStart)
	}
}

func slotTimesheet(hours []float64) *TimesheetInfo {
	entries := []TimesheetEntry{}
	total := 0.0
	for i, h := range hours {
		date := "2026-12-07"
		entries = append(entries, TimesheetEntry{
			Date: &date, ClientProject: "Acme : Acme - Platform 2026", Phase: "4: Platform Engineer", Hours: h, Row: i + 1,
		})
		total += h
	}
	id := "451604"
	return &TimesheetInfo{
		TimesheetID: &id, PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"),
		Status: strPtr("Open"), TotalHours: total, Found: true, URL: "https://example.test/timesheet", Entries: entries,
	}
}

func TestPreviewExistingSlotMatching(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-2180", Hours: 3},
		{Date: "2026-12-07", Label: "ACME-2180", Hours: 2},
		{Date: "2026-12-07", Label: "ACME-2239", Hours: 2},
	}
	// ACME-2180 mappings use phase "4: Platform Engineer" in testMappings.
	preview := BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{
		WeekStart: "2026-12-05", RequireDone: true, Timesheet: slotTimesheet([]float64{3, 2, 2}), WeekStartsOn: 6,
	})
	// First entry maps to phase "Platform Engineer" (no prefix) via ACME-1795? No:
	// ACME-2180 entries resolve to "4: Platform Engineer" matching the slot.
	existing := 0
	for _, e := range preview.Entries {
		if e.Existing {
			existing++
		}
		if e.Conflict != nil {
			t.Errorf("unexpected conflict: %s", *e.Conflict)
		}
	}
	if existing != 3 {
		t.Errorf("expected all 3 entries existing, got %d (%+v)", existing, preview.Entries)
	}

	preview = BuildPreviewFromEntries(entries, testMappings(), PreviewOptions{
		WeekStart: "2026-12-05", RequireDone: true, Timesheet: slotTimesheet([]float64{3, 2}), WeekStartsOn: 6,
	})
	for _, e := range preview.Entries {
		if e.Conflict == nil {
			t.Errorf("expected conflict for %+v", e)
		}
	}
	if preview.Entries[0].Conflict == nil || !strings.Contains(*preview.Entries[0].Conflict, "5h") || !strings.Contains(*preview.Entries[0].Conflict, "7h") {
		t.Errorf("expected conflict mentioning 5h vs 7h, got %v", preview.Entries[0].Conflict)
	}
}

func TestAuditEntries(t *testing.T) {
	entries := []TimeEntryInput{
		{Date: "2026-12-07", Label: "ACME-1795", Hours: 3},
		{Date: "2026-12-07", Label: "Internal - K8s course", Hours: 1},
	}
	id := "451604"
	full := SavedReport{
		URL: "https://example.test/report", TimesheetID: &id,
		PeriodStart: strPtr("2026-12-05"), PeriodEnd: strPtr("2026-12-11"), Status: strPtr("Submitted"), TotalHours: 4,
		Entries: []SavedReportEntry{
			{Date: strPtr("2026-12-07"), Client: "Acme", Project: "Acme - Platform 2026", ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", JiraID: "ACME-1795", Description: "Platform delivery", Hours: 3},
			{Date: strPtr("2026-12-07"), Client: "Globex", Project: "Globex - Internal", ClientProject: "Globex : Globex - Internal", Phase: "Internal activities", Notes: "K8s course", Hours: 1},
		},
	}
	result := AuditEntries(entries, testMappings(), full, "2026-12-05")
	if !result.Matched || len(result.Missing) != 0 || len(result.Extra) != 0 {
		t.Errorf("expected matched audit, got %+v", result)
	}

	partial := full
	partial.TotalHours = 2
	partial.Entries = []SavedReportEntry{full.Entries[0]}
	partial.Entries[0].Hours = 2
	result = AuditEntries(entries, testMappings(), partial, "2026-12-05")
	if result.Matched || len(result.Missing) != 1 || len(result.HoursDifferences) != 1 {
		t.Errorf("expected missing+hours diff, got matched=%v missing=%d diffs=%d", result.Matched, len(result.Missing), len(result.HoursDifferences))
	}
}

func TestNormalizeTimeEntries(t *testing.T) {
	good := []any{map[string]any{"date": "2026-12-07", "label": "ACME-1", "hours": 2.0}}
	if entries, err := NormalizeTimeEntries(good); err != nil || len(entries) != 1 {
		t.Errorf("bare array should normalize: %v %v", entries, err)
	}
	doc := map[string]any{"entries": good}
	if entries, err := NormalizeTimeEntries(doc); err != nil || len(entries) != 1 {
		t.Errorf("{entries} document should normalize: %v %v", entries, err)
	}

	bad := []struct {
		name string
		in   any
		want string
	}{
		{"dotted date", []any{map[string]any{"date": "07.12.2026", "label": "X", "hours": 1.0}}, "date"},
		{"invalid calendar date", []any{map[string]any{"date": "2026-02-30", "label": "X", "hours": 1.0}}, "invalid calendar date"},
		{"blank label", []any{map[string]any{"date": "2026-12-07", "label": " ", "hours": 1.0}}, "label"},
		{"zero hours", []any{map[string]any{"date": "2026-12-07", "label": "X", "hours": 0.0}}, "hours"},
		{"not a list", "nope", "JSON array"},
	}
	for _, tc := range bad {
		if _, err := NormalizeTimeEntries(tc.in); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}
