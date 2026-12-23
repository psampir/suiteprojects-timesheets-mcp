package app

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type PreviewOptions struct {
	WeekStart    string
	RequireDone  bool
	Timesheet    *TimesheetInfo
	WeekStartsOn int
}

func defaultWeekStart(parsed ParsedEntries, weekStartsOn int) string {
	weeks := append([]EntryWeek(nil), parsed.Weeks...)
	sort.Slice(weeks, func(i, j int) bool { return weeks[i].Start > weeks[j].Start })
	for _, week := range weeks {
		days := append([]EntryDay(nil), week.Days...)
		for di := len(days) - 1; di >= 0; di-- {
			entries := days[di].Entries
			for ei := len(entries) - 1; ei >= 0; ei-- {
				if entries[ei].Done && entries[ei].Hours != nil {
					return startOfSiteWeek(days[di].Date, weekStartsOn)
				}
			}
		}
	}
	if len(weeks) > 0 {
		latest := weeks[0]
		date := latest.Start
		if len(latest.Days) > 0 {
			date = latest.Days[0].Date
		}
		return startOfSiteWeek(date, weekStartsOn)
	}
	return startOfSiteWeek(todayISO(), weekStartsOn)
}

func fmtHours(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%dh", int64(value))
	}
	rounded := math.Round(value*100) / 100
	return fmt.Sprintf("%gh", rounded)
}

func fmtHoursPtr(value *float64) string {
	if value == nil {
		return "?"
	}
	return fmtHours(*value)
}

// BuildPreviewFromEntries builds the read-only plan for direct entries.
func BuildPreviewFromEntries(directEntries []TimeEntryInput, mappings MappingFile, options PreviewOptions) PreviewResult {
	parsed := ParsedEntriesFromEntries(directEntries)
	weekStartsOn := options.WeekStartsOn
	var weekStart string
	if options.WeekStart != "" {
		weekStart = startOfSiteWeek(options.WeekStart, weekStartsOn)
	} else {
		weekStart = defaultWeekStart(parsed, weekStartsOn)
	}
	// The open grid is ground truth for where its week starts. When the
	// caller already read it, align grouping to its actual period instead
	// of the configured week start, which may belong to another tenant.
	if options.Timesheet != nil && options.Timesheet.PeriodStart != nil && *options.Timesheet.PeriodStart != "" {
		weekStart = *options.Timesheet.PeriodStart
		if t, err := parseISODate(weekStart); err == nil {
			weekStartsOn = int(t.Weekday())
		}
	}
	weekEnd := addDays(weekStart, 6)
	if options.Timesheet != nil && options.Timesheet.PeriodEnd != nil && *options.Timesheet.PeriodEnd != "" {
		weekEnd = *options.Timesheet.PeriodEnd
	}
	requireDone := options.RequireDone
	timesheet := options.Timesheet

	warnings := append([]string(nil), parsed.Warnings...)
	if warnings == nil {
		warnings = []string{}
	}
	days := GetDaysForSiteWeek(parsed, weekStart)
	sourceWeeks := []string{}
	for _, week := range parsed.Weeks {
		for _, day := range days {
			if day.Date >= week.Start && day.Date <= week.End {
				sourceWeeks = append(sourceWeeks, week.Start+".."+week.End)
				break
			}
		}
	}

	entries := []PlannedEntry{}
	for _, entry := range directEntries {
		if entry.Date < weekStart || entry.Date > weekEnd {
			continue
		}
		entries = append(entries, ResolveDirectEntry(entry, mappings, requireDone))
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Date != entries[j].Date {
			return entries[i].Date < entries[j].Date
		}
		return entries[i].Label < entries[j].Label
	})

	// Match against the existing timesheet. A day/project/phase slot can span
	// several rows (for example two tickets on the same phase), so compare the
	// summed hours of the slot rather than the first matching row.
	var existingEntries []TimesheetEntry
	if timesheet != nil {
		existingEntries = timesheet.Entries
	}
	type slotTotal struct {
		date          string
		clientProject string
		phase         string
		hours         float64
	}
	slotKey := func(date, project, phase string) string {
		return date + "|" + NormalizeLabel(project) + "|" + NormalizeLabel(phase)
	}
	existingSlots := map[string]*slotTotal{}
	existingOrder := []string{}
	for _, existing := range existingEntries {
		if existing.Date == nil || existing.Hours <= 0 {
			continue
		}
		key := slotKey(*existing.Date, existing.ClientProject, existing.Phase)
		if slot, ok := existingSlots[key]; ok {
			slot.hours += existing.Hours
		} else {
			existingSlots[key] = &slotTotal{date: *existing.Date, clientProject: existing.ClientProject, phase: existing.Phase, hours: existing.Hours}
			existingOrder = append(existingOrder, key)
		}
	}

	plannedSlots := map[string]float64{}
	for _, planned := range entries {
		if planned.ClientProject == nil || planned.Phase == nil || planned.Hours == nil {
			continue
		}
		key := slotKey(planned.Date, *planned.ClientProject, *planned.Phase)
		plannedSlots[key] += *planned.Hours
	}

	for i := range entries {
		planned := &entries[i]
		if planned.ClientProject == nil || planned.Phase == nil || planned.Hours == nil {
			continue
		}
		key := slotKey(planned.Date, *planned.ClientProject, *planned.Phase)
		existingSlot, ok := existingSlots[key]
		if !ok {
			continue
		}
		plannedHours := plannedSlots[key]
		if math.Abs(existingSlot.hours-plannedHours) < 0.001 {
			planned.Existing = true
			planned.Warnings = append(planned.Warnings, "Already present in OpenAir with the same hours.")
		} else {
			conflict := fmt.Sprintf("OpenAir already has %s in this slot; the entries total %s.", fmtHours(existingSlot.hours), fmtHours(plannedHours))
			planned.Conflict = &conflict
			planned.Warnings = append(planned.Warnings, conflict)
		}
	}

	// Existing entries that are not represented in the entries.
	for _, key := range existingOrder {
		if _, ok := plannedSlots[key]; ok {
			continue
		}
		slot := existingSlots[key]
		warnings = append(warnings, fmt.Sprintf("OpenAir has an entry not in the plan: %s · %s / %s · %s", slot.date, slot.clientProject, slot.phase, fmtHours(slot.hours)))
	}

	totals := PreviewTotals{Planned: 0, Days: map[string]PreviewDayTotal{}}
	if timesheet != nil {
		totals.Existing = timesheet.TotalHours
	} else {
		for _, e := range existingEntries {
			totals.Existing += e.Hours
		}
	}

	for i := 0; i < 7; i++ {
		date := addDays(weekStart, i)
		var day *EntryDay
		for di := range days {
			if days[di].Date == date {
				day = &days[di]
				break
			}
		}
		plannedHours := 0.0
		skipped := 0
		for _, e := range entries {
			if e.Date != date {
				continue
			}
			if e.Hours != nil && (e.Done || !requireDone) {
				plannedHours += *e.Hours
			}
			if e.Status == "skipped" {
				skipped++
			}
		}
		totals.Days[date] = PreviewDayTotal{Planned: plannedHours, Declared: nil}
		totals.Planned += plannedHours

		if day == nil {
			switch weekdayShort(date) {
			case "Mon", "Tue", "Wed", "Thu", "Fri":
				warnings = append(warnings, fmt.Sprintf("No entries for %s (%s).", formatDay(date), weekdayShort(date)))
			}
			continue
		}
		if skipped > 0 {
			noun := "entries are"
			if skipped == 1 {
				noun = "entry is"
			}
			warnings = append(warnings, fmt.Sprintf("%s: %d %s not marked done and will not be filled.", formatDay(date), skipped, noun))
		}
	}

	missing := 0
	unmapped := 0
	for _, e := range entries {
		if e.Status == "missing-hours" {
			missing++
		}
		if e.Status == "unmapped" {
			unmapped++
		}
	}
	if missing > 0 {
		noun := "entries have"
		if missing == 1 {
			noun = "entry has"
		}
		warnings = append(warnings, fmt.Sprintf("%d %s no hours.", missing, noun))
	}
	if unmapped > 0 {
		noun := "entries have"
		if unmapped == 1 {
			noun = "entry has"
		}
		warnings = append(warnings, fmt.Sprintf("%d %s no project/phase mapping.", unmapped, noun))
	}

	if entries == nil {
		entries = []PlannedEntry{}
	}
	return PreviewResult{
		WeekStart:   weekStart,
		WeekEnd:     weekEnd,
		SourceWeeks: sourceWeeks,
		Timesheet:   timesheet,
		Entries:     entries,
		Warnings:    warnings,
		Totals:      totals,
	}
}

func previewCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

func FormatPreviewTable(preview PreviewResult) string {
	status := "no timesheet found yet"
	if preview.Timesheet != nil {
		status = fmt.Sprintf("timesheet %s · %s · %s", strOr(preview.Timesheet.TimesheetID, "?"), strOr(preview.Timesheet.Status, "?"), fmtHours(preview.Timesheet.TotalHours))
	}
	lines := []string{
		fmt.Sprintf("Week: %s (%s)", formatRange(preview.WeekStart, preview.WeekEnd), status),
		"",
		"| Date | Label | Project / Phase | JIRA ID | Notes | Hours | Status |",
		"| --- | --- | --- | --- | --- | ---: | --- |",
	}
	for _, entry := range preview.Entries {
		where := "—"
		if entry.ClientProject != nil {
			where = *entry.ClientProject + " / " + strOr(entry.Phase, "?")
		}
		flags := []string{entry.Status}
		if entry.Existing {
			flags = append(flags, "already present")
		}
		if entry.Conflict != nil {
			flags = append(flags, "conflict")
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |",
			formatDay(entry.Date), previewCell(entry.Label), previewCell(where), previewCell(strVal(entry.JiraID)), previewCell(entry.Notes), fmtHoursPtr(entry.Hours), strings.Join(flags, ", ")))
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("Planned: %s · Already in OpenAir: %s", fmtHours(preview.Totals.Planned), fmtHours(preview.Totals.Existing)))
	if len(preview.Warnings) > 0 {
		lines = append(lines, "", "Warnings:")
		for _, w := range preview.Warnings {
			lines = append(lines, "- "+w)
		}
	}
	return strings.Join(lines, "\n")
}
