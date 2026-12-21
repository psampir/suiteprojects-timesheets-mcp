package app

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

type AuditSlot struct {
	Key           string
	Date          string
	ClientProject string
	Phase         string
	JiraID        string
	Hours         float64
	Labels        []string
	Notes         []string
}

type AuditFieldDifference struct {
	Date          string
	ClientProject string
	Phase         string
	JiraID        string
	EntryNotes    string
	SavedNotes    string
}

type AuditHoursDifference struct {
	Date          string
	ClientProject string
	Phase         string
	JiraID        string
	EntryHours    float64
	SavedHours    float64
}

type AuditDayRow struct {
	Date       string
	EntryHours float64
	SavedHours float64
	Difference float64
}

type AuditExtraSlot struct {
	AuditSlot
	SavedHours float64
}

type AuditResult struct {
	WeekStart        string
	WeekEnd          string
	TimesheetID      *string
	Status           *string
	EntryTotal       float64
	SavedTotal       float64
	Matched          bool
	Days             []AuditDayRow
	Missing          []AuditSlot
	Extra            []AuditExtraSlot
	HoursDifferences []AuditHoursDifference
	FieldDifferences []AuditFieldDifference
	EntryIssues      []string
}

var phasePrefixPattern = regexp.MustCompile(`^\s*\d+(?:\.\d+)?\s*[:.)-]?\s*`)

func normalizePhase(value string) string {
	return NormalizeLabel(phasePrefixPattern.ReplaceAllString(value, ""))
}

func normalizeJira(value string) string {
	return strings.Join(strings.Fields(strings.ToUpper(strings.TrimSpace(value))), " ")
}

func auditSlotKey(date, clientProject, phase, jiraID string) string {
	return strings.Join([]string{
		date,
		NormalizeLabel(clientProject),
		normalizePhase(phase),
		normalizeJira(jiraID),
	}, "|")
}

func AuditEntries(directEntries []TimeEntryInput, mappings MappingFile, saved SavedReport, weekStart string) AuditResult {
	weekEnd := addDays(weekStart, 6)
	entryIssues := []string{}
	entrySlots := map[string]*AuditSlot{}
	entryOrder := []string{}

	plannedList := []PlannedEntry{}
	for _, entry := range directEntries {
		if entry.Date < weekStart || entry.Date > weekEnd {
			continue
		}
		plannedList = append(plannedList, ResolveDirectEntry(entry, mappings, false))
	}

	for _, planned := range plannedList {
		if planned.Hours == nil {
			entryIssues = append(entryIssues, fmt.Sprintf("%s %s: no hours.", planned.Date, planned.Label))
			continue
		}
		if planned.ClientProject == nil || planned.Phase == nil {
			entryIssues = append(entryIssues, fmt.Sprintf("%s %s: no project/phase mapping.", planned.Date, planned.Label))
			continue
		}
		jiraID := strVal(planned.JiraID)
		key := auditSlotKey(planned.Date, *planned.ClientProject, *planned.Phase, jiraID)
		if existing, ok := entrySlots[key]; ok {
			existing.Hours += *planned.Hours
			existing.Labels = append(existing.Labels, planned.Label)
			if planned.Notes != "" {
				existing.Notes = append(existing.Notes, planned.Notes)
			}
		} else {
			slot := &AuditSlot{
				Key:           key,
				Date:          planned.Date,
				ClientProject: *planned.ClientProject,
				Phase:         *planned.Phase,
				JiraID:        jiraID,
				Hours:         *planned.Hours,
				Labels:        []string{planned.Label},
			}
			if planned.Notes != "" {
				slot.Notes = []string{planned.Notes}
			}
			entrySlots[key] = slot
			entryOrder = append(entryOrder, key)
		}
	}

	savedSlots := map[string]*AuditSlot{}
	savedOrder := []string{}
	for _, entry := range saved.Entries {
		if entry.Date == nil || entry.Hours <= 0 {
			continue
		}
		key := auditSlotKey(*entry.Date, entry.ClientProject, entry.Phase, entry.JiraID)
		if existing, ok := savedSlots[key]; ok {
			existing.Hours += entry.Hours
			if entry.Notes != "" {
				existing.Notes = append(existing.Notes, entry.Notes)
			}
		} else {
			slot := &AuditSlot{
				Key:           key,
				Date:          *entry.Date,
				ClientProject: entry.ClientProject,
				Phase:         entry.Phase,
				JiraID:        entry.JiraID,
				Hours:         entry.Hours,
			}
			if entry.Notes != "" {
				slot.Notes = []string{entry.Notes}
			}
			savedSlots[key] = slot
			savedOrder = append(savedOrder, key)
		}
	}

	missing := []AuditSlot{}
	extra := []AuditExtraSlot{}
	hoursDifferences := []AuditHoursDifference{}
	fieldDifferences := []AuditFieldDifference{}

	for _, key := range entryOrder {
		entrySlot := entrySlots[key]
		savedSlot, ok := savedSlots[key]
		if !ok {
			missing = append(missing, *entrySlot)
			continue
		}
		if math.Abs(entrySlot.Hours-savedSlot.Hours) > 0.001 {
			hoursDifferences = append(hoursDifferences, AuditHoursDifference{
				Date: entrySlot.Date, ClientProject: entrySlot.ClientProject, Phase: entrySlot.Phase, JiraID: entrySlot.JiraID,
				EntryHours: entrySlot.Hours, SavedHours: savedSlot.Hours,
			})
		}
		entryNotes := strings.TrimSpace(strings.Join(entrySlot.Notes, "; "))
		savedNotes := strings.TrimSpace(strings.Join(savedSlot.Notes, "; "))
		if NormalizeLabel(entryNotes) != NormalizeLabel(savedNotes) {
			fieldDifferences = append(fieldDifferences, AuditFieldDifference{
				Date: entrySlot.Date, ClientProject: entrySlot.ClientProject, Phase: entrySlot.Phase, JiraID: entrySlot.JiraID,
				EntryNotes: entryNotes, SavedNotes: savedNotes,
			})
		}
	}
	for _, key := range savedOrder {
		if _, ok := entrySlots[key]; !ok {
			savedSlot := savedSlots[key]
			extra = append(extra, AuditExtraSlot{AuditSlot: *savedSlot, SavedHours: savedSlot.Hours})
		}
	}

	dateSet := map[string]bool{}
	for _, slot := range entrySlots {
		dateSet[slot.Date] = true
	}
	for _, slot := range savedSlots {
		dateSet[slot.Date] = true
	}
	dates := make([]string, 0, len(dateSet))
	for date := range dateSet {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	dayRows := []AuditDayRow{}
	for _, date := range dates {
		entryHours, savedHours := 0.0, 0.0
		for _, slot := range entrySlots {
			if slot.Date == date {
				entryHours += slot.Hours
			}
		}
		for _, slot := range savedSlots {
			if slot.Date == date {
				savedHours += slot.Hours
			}
		}
		dayRows = append(dayRows, AuditDayRow{Date: date, EntryHours: entryHours, SavedHours: savedHours, Difference: savedHours - entryHours})
	}

	entryTotal := 0.0
	for _, slot := range entrySlots {
		entryTotal += slot.Hours
	}
	savedTotal := saved.TotalHours
	if savedTotal == 0 {
		for _, e := range saved.Entries {
			savedTotal += e.Hours
		}
	}

	return AuditResult{
		WeekStart:        weekStart,
		WeekEnd:          weekEnd,
		TimesheetID:      saved.TimesheetID,
		Status:           saved.Status,
		EntryTotal:       entryTotal,
		SavedTotal:       savedTotal,
		Matched:          len(missing) == 0 && len(extra) == 0 && len(hoursDifferences) == 0 && len(fieldDifferences) == 0 && len(entryIssues) == 0,
		Days:             dayRows,
		Missing:          missing,
		Extra:            extra,
		HoursDifferences: hoursDifferences,
		FieldDifferences: fieldDifferences,
		EntryIssues:      entryIssues,
	}
}

func FormatAuditResult(result AuditResult, saved *SavedReport) string {
	lines := []string{
		fmt.Sprintf("Audit week %s - %s · timesheet %s · %s", formatDay(result.WeekStart), formatDay(result.WeekEnd), strOr(result.TimesheetID, "?"), strOr(result.Status, "?")),
		fmt.Sprintf("Entries total: %s · Saved total: %s", fmtHours(result.EntryTotal), fmtHours(result.SavedTotal)),
		"",
		"| Day | Entries | Saved | Diff |",
		"| --- | ---: | ---: | ---: |",
	}
	for _, day := range result.Days {
		diff := "0"
		if math.Abs(day.Difference) >= 0.001 {
			prefix := ""
			if day.Difference > 0 {
				prefix = "+"
			}
			diff = prefix + fmtHours(day.Difference)
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s |", formatDay(day.Date), fmtHours(day.EntryHours), fmtHours(day.SavedHours), diff))
	}
	if result.Matched {
		lines = append(lines, "", "Result: saved timesheet matches the supplied entries (hours, projects/phases, JIRA IDs, notes).")
		return strings.Join(lines, "\n")
	}
	if len(result.Missing) > 0 {
		lines = append(lines, "", "In entries but missing in saved timesheet:")
		for _, slot := range result.Missing {
			jira := slot.JiraID
			if jira == "" {
				jira = "(no JIRA ID)"
			}
			lines = append(lines, fmt.Sprintf("- %s · %s / %s · %s · %s", slot.Date, slot.ClientProject, slot.Phase, jira, fmtHours(slot.Hours)))
		}
	}
	if len(result.Extra) > 0 {
		lines = append(lines, "", "In saved timesheet but not in entries:")
		for _, slot := range result.Extra {
			jira := slot.JiraID
			if jira == "" {
				jira = "(no JIRA ID)"
			}
			lines = append(lines, fmt.Sprintf("- %s · %s / %s · %s · %s", slot.Date, slot.ClientProject, slot.Phase, jira, fmtHours(slot.SavedHours)))
		}
	}
	if len(result.HoursDifferences) > 0 {
		lines = append(lines, "", "Hours differ:")
		for _, diff := range result.HoursDifferences {
			jira := diff.JiraID
			if jira == "" {
				jira = "(no JIRA ID)"
			}
			lines = append(lines, fmt.Sprintf("- %s · %s / %s · %s · entries %s vs saved %s", diff.Date, diff.ClientProject, diff.Phase, jira, fmtHours(diff.EntryHours), fmtHours(diff.SavedHours)))
		}
	}
	if len(result.FieldDifferences) > 0 {
		lines = append(lines, "", "Notes differ:")
		for _, diff := range result.FieldDifferences {
			jira := diff.JiraID
			if jira == "" {
				jira = "(no JIRA ID)"
			}
			lines = append(lines, fmt.Sprintf("- %s · %s / %s · %s · entries \"%s\" vs saved \"%s\"", diff.Date, diff.ClientProject, diff.Phase, jira, diff.EntryNotes, diff.SavedNotes))
		}
	}
	if len(result.EntryIssues) > 0 {
		lines = append(lines, "", "Entry issues:")
		for _, issue := range result.EntryIssues {
			lines = append(lines, "- "+issue)
		}
	}
	if saved != nil && len(saved.Entries) > 0 {
		lines = append(lines, "", fmt.Sprintf("Saved entries (%d):", len(saved.Entries)))
		lines = append(lines, "| Date | Client : Project | Phase | JIRA ID | Notes | Hours |", "| --- | --- | --- | --- | --- | ---: |")
		for _, entry := range saved.Entries {
			lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s |", strOr(entry.Date, "?"), previewCell(entry.ClientProject), previewCell(entry.Phase), previewCell(entry.JiraID), previewCell(entry.Notes), fmtHours(entry.Hours)))
		}
	}
	return strings.Join(lines, "\n")
}
