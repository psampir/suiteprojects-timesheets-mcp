package app

import (
	"fmt"
	"strings"
)

func FormatHistoryList(data HistoryListResult) string {
	rng := ""
	if data.From != nil || data.To != nil {
		rng = fmt.Sprintf(" · %s … %s", strOr(data.From, "…"), strOr(data.To, "…"))
	}
	lines := []string{fmt.Sprintf("Timesheets (%s%s) · %d row(s)", data.Status, rng, len(data.Rows))}
	if len(data.Rows) == 0 {
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", "| Week start | Week end | Status | Hours | ID | Title |", "| --- | --- | --- | ---: | --- | --- |")
	for _, row := range data.Rows {
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s |",
			previewCell(row.PeriodStart), previewCell(row.PeriodEnd), previewCell(row.Status), fmtHours(row.TotalHours), previewCell(row.TimesheetID), previewCell(row.Title)))
	}
	return strings.Join(lines, "\n")
}

func FormatSavedReport(report SavedReport) string {
	period := "period ?"
	if report.PeriodStart != nil {
		period = fmt.Sprintf("%s → %s", *report.PeriodStart, strOr(report.PeriodEnd, "?"))
	}
	lines := []string{
		fmt.Sprintf("Timesheet %s · %s · %s · %s", strOr(report.TimesheetID, "?"), period, strOr(report.Status, "?"), fmtHours(report.TotalHours)),
	}
	if len(report.Parts) > 1 {
		parts := []string{}
		for _, part := range report.Parts {
			parts = append(parts, fmt.Sprintf("%s (%s, %s)", strOr(part.TimesheetID, "?"), strOr(part.Status, "?"), fmtHours(part.TotalHours)))
		}
		lines = append(lines, "Parts: "+strings.Join(parts, " · "))
	}
	if len(report.Entries) == 0 {
		lines = append(lines, "No entries.")
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", "| Date | Client : Project | Phase | JIRA ID | Notes | Hours |", "| --- | --- | --- | --- | --- | ---: |")
	for _, entry := range report.Entries {
		date := "?"
		if entry.Date != nil {
			date = formatDay(*entry.Date)
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s |",
			date, previewCell(entry.ClientProject), previewCell(entry.Phase), previewCell(entry.JiraID), previewCell(entry.Notes), fmtHours(entry.Hours)))
	}
	days := map[string]float64{}
	order := []string{}
	for _, entry := range report.Entries {
		if entry.Date == nil {
			continue
		}
		if _, ok := days[*entry.Date]; !ok {
			order = append(order, *entry.Date)
		}
		days[*entry.Date] += entry.Hours
	}
	if len(days) > 0 {
		parts := []string{}
		for _, date := range order {
			parts = append(parts, fmt.Sprintf("%s %s", formatDay(date), fmtHours(days[date])))
		}
		lines = append(lines, "", "Day totals: "+strings.Join(parts, " · "))
	}
	return strings.Join(lines, "\n")
}

func FormatHistorySearch(data HistorySearchResult) string {
	lines := []string{fmt.Sprintf("Search %q in %d saved timesheet(s) · %d match(es)", data.Query, data.Scanned, len(data.Matches))}
	if data.SkippedOpen > 0 {
		lines = append(lines, fmt.Sprintf("Skipped %d open/not-saved timesheet(s) in range (only saved reports are searched).", data.SkippedOpen))
	}
	if len(data.Matches) == 0 {
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", "| Week start | Status | Date | Client : Project | Phase | JIRA ID | Notes | Hours |", "| --- | --- | --- | --- | --- | --- | --- | ---: |")
	for _, match := range data.Matches {
		date := "?"
		if match.Date != nil {
			date = formatDay(*match.Date)
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s |",
			previewCell(match.WeekStart), previewCell(match.Status), date, previewCell(match.ClientProject), previewCell(match.Phase), previewCell(match.JiraID), previewCell(match.Notes), fmtHours(match.Hours)))
	}
	return strings.Join(lines, "\n")
}
