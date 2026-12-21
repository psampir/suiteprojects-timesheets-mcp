package app

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type LoadedSource struct {
	Kind    string // "entries" or "none"
	Entries []TimeEntryInput
	Label   string
}

var jiraKeyPattern = regexp.MustCompile(`(?:^|\s)([A-Za-z][A-Za-z0-9]+-\d+)\b`)

func extractJiraKey(text string) *string {
	match := jiraKeyPattern.FindStringSubmatch(text)
	if match == nil {
		return nil
	}
	return strPtr(strings.ToUpper(match[1]))
}

func optionalStringField(record map[string]json.RawMessage, where, field string) (string, bool, error) {
	raw, ok := record[field]
	if !ok || string(raw) == "null" {
		return "", false, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false, fmt.Errorf("%s: field %q must be a string", where, field)
	}
	return s, true, nil
}

// NormalizeTimeEntries validates entries from an unknown JSON payload (a bare
// array or a {"entries": [...]} document) coming from a JSON source file or
// CLI --stdin/--entries-file.
func NormalizeTimeEntries(raw any) ([]TimeEntryInput, error) {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	return normalizeTimeEntriesJSON(data)
}

func normalizeTimeEntriesJSON(data []byte) ([]TimeEntryInput, error) {
	var list []json.RawMessage
	var doc struct {
		Entries []json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		if err2 := json.Unmarshal(data, &doc); err2 != nil || doc.Entries == nil {
			return nil, fmt.Errorf(`entries must be a JSON array or an object like {"entries": [...]}`)
		}
		list = doc.Entries
	}
	if list == nil {
		return nil, fmt.Errorf(`entries must be a JSON array or an object like {"entries": [...]}`)
	}

	entries := make([]TimeEntryInput, 0, len(list))
	for i, item := range list {
		where := fmt.Sprintf("entries[%d]", i)
		var record map[string]json.RawMessage
		if err := json.Unmarshal(item, &record); err != nil {
			return nil, fmt.Errorf("%s: must be an object", where)
		}
		date, _, err := optionalStringField(record, where, "date")
		if err != nil {
			return nil, err
		}
		label, _, err := optionalStringField(record, where, "label")
		if err != nil {
			return nil, err
		}
		if len(date) != 10 || !isValidISODate(date) {
			if date != "" && len(date) == 10 {
				// Shape looks right but the calendar date is invalid.
				if _, perr := parseISODate(date); perr != nil {
					return nil, fmt.Errorf("%s: invalid calendar date %q", where, date)
				}
			}
			return nil, fmt.Errorf("%s: \"date\" is required in YYYY-MM-DD form", where)
		}
		if strings.TrimSpace(label) == "" {
			return nil, fmt.Errorf("%s: \"label\" is required", where)
		}
		var hours float64
		hoursRaw, ok := record["hours"]
		if !ok || json.Unmarshal(hoursRaw, &hours) != nil || hours <= 0 || hours > 24 {
			return nil, fmt.Errorf("%s: \"hours\" must be a number greater than 0 and at most 24", where)
		}
		entry := TimeEntryInput{Date: date, Label: strings.TrimSpace(label), Hours: hours}
		for _, field := range []string{"jiraId", "clientProject", "phase", "description", "notes"} {
			value, present, err := optionalStringField(record, where, field)
			if err != nil {
				return nil, err
			}
			if !present {
				continue
			}
			switch field {
			case "jiraId":
				entry.JiraID = value
			case "clientProject":
				entry.ClientProject = value
			case "phase":
				entry.Phase = value
			case "description":
				entry.Description = value
			case "notes":
				entry.Notes = value
			}
		}
		if doneRaw, ok := record["done"]; ok {
			var done bool
			if err := json.Unmarshal(doneRaw, &done); err != nil {
				return nil, fmt.Errorf("%s: \"done\" must be a boolean", where)
			}
			entry.Done = &done
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// LoadSource loads the configured source. Default ("none") is the file-less
// workflow: callers pass entries directly. An optional JSON entries file can
// be configured as a fallback source for users who keep one.
func LoadSource(config *AppConfig) (LoadedSource, error) {
	if config.SourceType == SourceNone {
		return LoadedSource{Kind: "none", Label: "direct entries (no file source configured)"}, nil
	}
	data, err := os.ReadFile(config.SourcePath)
	if err != nil {
		return LoadedSource{}, fmt.Errorf(
			"entries source not found at %s. Run \"suiteprojects-timesheets setup\", set TIMESHEET_SOURCE_PATH, or pass entries directly to the tool",
			config.SourcePath)
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return LoadedSource{}, fmt.Errorf("entries source is not valid JSON: %s", config.SourcePath)
	}
	entries, err := NormalizeTimeEntries(parsed)
	if err != nil {
		return LoadedSource{}, err
	}
	return LoadedSource{Kind: "entries", Entries: entries, Label: config.SourcePath}, nil
}

// ParsedEntriesFromEntries groups direct entries by date into the shared
// parsed shape used by preview/audit.
func ParsedEntriesFromEntries(entries []TimeEntryInput) ParsedEntries {
	byDate := map[string]*EntryDay{}
	sorted := append([]TimeEntryInput(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].dateLess(sorted[j]) })
	for _, entry := range sorted {
		day, ok := byDate[entry.Date]
		if !ok {
			day = &EntryDay{Date: entry.Date}
			byDate[entry.Date] = day
		}
		jiraKey := extractJiraKey(entry.Label)
		description := strings.TrimSpace(entry.Description)
		if description == "" {
			description = entry.Label
			if jiraKey != nil {
				description = strings.TrimSpace(strings.Trim(*jiraKey, " \t-–—,.:"))
				description = strings.TrimSpace(strings.Replace(entry.Label, *jiraKey, "", 1))
				description = strings.Trim(description, " \t-–—,.:")
			}
		}
		done := true
		if entry.Done != nil {
			done = *entry.Done
		}
		day.Entries = append(day.Entries, SourceEntry{
			Date:        entry.Date,
			Hours:       floatPtr(entry.Hours),
			Done:        done,
			Label:       entry.Label,
			JiraKey:     jiraKey,
			Description: description,
		})
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	start, end := todayISO(), todayISO()
	if len(dates) > 0 {
		start, end = dates[0], dates[len(dates)-1]
	}
	week := EntryWeek{Start: start, End: end}
	for _, date := range dates {
		week.Days = append(week.Days, *byDate[date])
	}
	if week.Days == nil {
		week.Days = []EntryDay{}
	}
	return ParsedEntries{Weeks: []EntryWeek{week}, Warnings: []string{}}
}

func (e TimeEntryInput) dateLess(other TimeEntryInput) bool { return e.Date < other.Date }

func GetDaysForSiteWeek(parsed ParsedEntries, weekStart string) []EntryDay {
	weekEnd := addDays(weekStart, 6)
	byDate := map[string]EntryDay{}
	for _, week := range parsed.Weeks {
		if week.Start > weekEnd || week.End < weekStart {
			continue
		}
		for _, day := range week.Days {
			if isWithinWeek(day.Date, weekStart) {
				byDate[day.Date] = day
			}
		}
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	out := make([]EntryDay, 0, len(dates))
	for _, date := range dates {
		out = append(out, byDate[date])
	}
	return out
}
