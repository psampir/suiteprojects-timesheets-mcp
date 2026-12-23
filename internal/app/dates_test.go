package app

import "testing"

func TestStartOfSiteWeek(t *testing.T) {
	cases := []struct {
		iso          string
		weekStartsOn int
		want         string
	}{
		{"2026-12-16", 6, "2026-12-12"}, // Wednesday in a Saturday-start week
		{"2026-12-16", 1, "2026-12-14"}, // Wednesday in a Monday-start week
		{"2026-12-13", 6, "2026-12-12"}, // Sunday belongs to the Saturday week
		{"2026-12-13", 0, "2026-12-13"}, // Sunday starts a Sunday week
		{"2026-12-14", 1, "2026-12-14"}, // Monday starts its own week
		{"2026-12-12", 1, "2026-12-07"}, // Saturday belongs to the previous Monday week
	}
	for _, tc := range cases {
		if got := startOfSiteWeek(tc.iso, tc.weekStartsOn); got != tc.want {
			t.Errorf("startOfSiteWeek(%s, %d) = %s, want %s", tc.iso, tc.weekStartsOn, got, tc.want)
		}
	}
}

func TestRequestedWeekDate(t *testing.T) {
	entries := []TimeEntryInput{{Date: "2026-12-15", Label: "ACME-1795", Hours: 1}}
	if got := requestedWeekDate("2026-12-16", entries); got != "2026-12-16" {
		t.Errorf("explicit week arg should win, got %s", got)
	}
	if got := requestedWeekDate("", entries); got != "2026-12-15" {
		t.Errorf("first entry date should be the fallback, got %s", got)
	}
	dotted := []TimeEntryInput{{Date: "15.12.2026", Label: "ACME-1795", Hours: 1}}
	if got := requestedWeekDate("", dotted); got != "2026-12-15" {
		t.Errorf("dotted entry date should parse to ISO, got %s", got)
	}
	if got := requestedWeekDate("", nil); got != "" {
		t.Errorf("no inputs should give empty, got %s", got)
	}
}

func TestPreviewUsesTimesheetPeriodStart(t *testing.T) {
	// Config says Saturday weeks, but the open grid is a Monday-start week
	// (2026-12-14 to 2026-12-20). The preview must align to the grid's
	// actual period instead of the configured Saturday boundary, which
	// would otherwise split the Monday/Tuesday entries across weeks.
	mon := "2026-12-14"
	id := "999002"
	ts := &TimesheetInfo{
		TimesheetID: &id, PeriodStart: &mon, PeriodEnd: strPtr("2026-12-20"),
		Status: strPtr("Open"), Found: true, URL: "https://example.test/timesheet",
		Entries: []TimesheetEntry{
			{Date: strPtr("2026-12-14"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 2, Row: 1},
			{Date: strPtr("2026-12-15"), ClientProject: "Acme : Acme - Platform 2026", Phase: "Platform Engineer", Hours: 1, Row: 1},
		},
	}
	preview := BuildPreviewFromEntries([]TimeEntryInput{
		{Date: "2026-12-14", Label: "ACME-1795", Hours: 2},
		{Date: "2026-12-15", Label: "ACME-1795", Hours: 1},
	}, testMappings(), PreviewOptions{WeekStartsOn: 6, RequireDone: true, Timesheet: ts})

	if preview.WeekStart != "2026-12-14" {
		t.Errorf("expected preview week to follow the grid period start 2026-12-14, got %s", preview.WeekStart)
	}
	if len(preview.Entries) != 2 {
		t.Fatalf("expected 2 planned entries, got %d (%+v)", len(preview.Entries), preview.Entries)
	}
	for _, e := range preview.Entries {
		if e.Status != "ready" {
			t.Errorf("entry %s (%s) should be ready against the Monday week, got status %s conflict %v", e.Label, e.Date, e.Status, e.Conflict)
		}
	}
}
