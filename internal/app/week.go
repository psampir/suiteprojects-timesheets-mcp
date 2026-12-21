package app

import "sort"

// ResolveWeekStartFromEntries: explicit arg, else the week of the earliest
// entry, else today — all in the configured week-start day.
func ResolveWeekStartFromEntries(entries []TimeEntryInput, raw string, weekStartsOn int) (string, error) {
	if raw != "" {
		parsed, err := parseWeekArg(raw)
		if err != nil {
			return "", err
		}
		return startOfSiteWeek(parsed, weekStartsOn), nil
	}
	dates := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Date != "" {
			dates = append(dates, e.Date)
		}
	}
	sort.Strings(dates)
	first := todayISO()
	if len(dates) > 0 {
		first = dates[0]
	}
	return startOfSiteWeek(first, weekStartsOn), nil
}
