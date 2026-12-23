package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const isoLayout = "2006-01-02"

func parseISODate(iso string) (time.Time, error) {
	return time.Parse(isoLayout, iso)
}

func toISODate(t time.Time) string {
	return t.Format(isoLayout)
}

func isValidISODate(iso string) bool {
	if len(iso) != 10 {
		return false
	}
	_, err := parseISODate(iso)
	return err == nil
}

func addDays(iso string, days int) string {
	t, err := parseISODate(iso)
	if err != nil {
		return iso
	}
	return toISODate(t.AddDate(0, 0, days))
}

func diffDays(fromISO, toISO string) int {
	a, err1 := parseISODate(fromISO)
	b, err2 := parseISODate(toISO)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

func isWithinWeek(iso, weekStart string) bool {
	diff := diffDays(weekStart, iso)
	return diff >= 0 && diff <= 6
}

// StartOfSiteWeek returns the first day of the tenant week containing iso.
// weekStartsOn: 0 = Sunday ... 6 = Saturday (Saturday is the default).
func startOfSiteWeek(iso string, weekStartsOn int) string {
	t, err := parseISODate(iso)
	if err != nil {
		return iso
	}
	offset := (int(t.Weekday()) - weekStartsOn + 7) % 7
	return addDays(iso, -offset)
}

// requestedWeekDate resolves the calendar date the caller means by "this
// week": the explicit week argument when present, otherwise the first
// entry date. Used for containment checks against the actually open
// timesheet period, so it must not depend on the configured week start.
func requestedWeekDate(weekArg string, entries []TimeEntryInput) string {
	if weekArg != "" {
		if parsed, err := parseWeekArg(weekArg); err == nil {
			return parsed
		}
	}
	for _, e := range entries {
		if e.Date != "" {
			if parsed, err := parseWeekArg(e.Date); err == nil {
				return parsed
			}
		}
	}
	return ""
}

func endOfSiteWeek(iso string, weekStartsOn int) string {
	return addDays(startOfSiteWeek(iso, weekStartsOn), 6)
}

var weekdayShortNames = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
var monthShortNames = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

func weekdayShort(iso string) string {
	t, err := parseISODate(iso)
	if err != nil {
		return "?"
	}
	return weekdayShortNames[int(t.Weekday())]
}

func formatDay(iso string) string {
	t, err := parseISODate(iso)
	if err != nil {
		return iso
	}
	return fmt.Sprintf("%s %d %s", weekdayShortNames[int(t.Weekday())], t.Day(), monthShortNames[int(t.Month())-1])
}

func formatRange(startISO, endISO string) string {
	start, err1 := parseISODate(startISO)
	end, err2 := parseISODate(endISO)
	if err1 != nil || err2 != nil {
		return fmt.Sprintf("%s - %s", startISO, endISO)
	}
	return fmt.Sprintf("%s %d - %s %d, %d",
		monthShortNames[int(start.Month())-1], start.Day(),
		monthShortNames[int(end.Month())-1], end.Day(), end.Year())
}

func todayISO() string {
	return time.Now().Format(isoLayout)
}

// ParseWeekArg parses YYYY-MM-DD or DD.MM.YYYY (dashes also accepted in the
// dotted form) and returns YYYY-MM-DD.
func parseWeekArg(raw string) (string, error) {
	if isValidISODate(raw) {
		return raw, nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '.' || r == '-' })
	if len(parts) == 3 && len(parts[2]) == 4 {
		iso := fmt.Sprintf("%04s-%02s-%02s", parts[2], pad2Str(parts[1]), pad2Str(parts[0]))
		// Re-pad year properly in case of odd input.
		year, _ := strconv.Atoi(parts[2])
		iso = fmt.Sprintf("%04d-%02s-%02s", year, pad2Str(parts[1]), pad2Str(parts[0]))
		if isValidISODate(iso) {
			return iso, nil
		}
	}
	return "", fmt.Errorf("could not parse week %q. Use YYYY-MM-DD or DD.MM.YYYY", raw)
}

func pad2Str(s string) string {
	n, err := strconv.Atoi(s)
	if err != nil {
		return s
	}
	return fmt.Sprintf("%02d", n)
}
