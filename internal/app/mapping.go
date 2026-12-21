package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

func EmptyMappings() MappingFile {
	return MappingFile{Version: 1, Mappings: []Mapping{}}
}

func LoadMappings(filePath string) (MappingFile, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return EmptyMappings(), nil
		}
		return EmptyMappings(), err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return EmptyMappings(), nil
	}
	var parsed struct {
		Version  int              `json:"version"`
		Mappings []map[string]any `json:"mappings"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return EmptyMappings(), err
	}
	if parsed.Mappings == nil {
		return EmptyMappings(), nil
	}
	out := MappingFile{Version: 1, Mappings: []Mapping{}}
	for _, raw := range parsed.Mappings {
		label, _ := raw["label"].(string)
		clientProject, _ := raw["clientProject"].(string)
		phase, _ := raw["phase"].(string)
		if label == "" || clientProject == "" || phase == "" {
			continue
		}
		m := Mapping{Label: label, ClientProject: clientProject, Phase: phase}
		if v, ok := raw["jiraId"].(string); ok {
			m.JiraID = v
		}
		if v, ok := raw["notes"].(string); ok {
			m.Notes = v
		}
		if v, ok := raw["source"].(string); ok {
			m.Source = v
		}
		if v, ok := raw["updatedAt"].(string); ok {
			m.UpdatedAt = v
		}
		if m.JiraID == "" {
			if LooksLikeJiraKey(m.Label) {
				m.JiraID = m.Label
			}
		}
		out.Mappings = append(out.Mappings, m)
	}
	return out, nil
}

func SaveMappings(filePath string, file MappingFile) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	sorted := MappingFile{Version: 1, Mappings: append([]Mapping(nil), file.Mappings...)}
	sort.Slice(sorted.Mappings, func(i, j int) bool {
		return strings.ToLower(sorted.Mappings[i].Label) < strings.ToLower(sorted.Mappings[j].Label)
	})
	if sorted.Mappings == nil {
		sorted.Mappings = []Mapping{}
	}
	data, err := json.MarshalIndent(sorted, "", "  ")
	if err != nil {
		return err
	}
	tmp := filePath + ".tmp-" + itoa(os.Getpid())
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filePath)
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func NormalizeLabel(label string) string {
	lower := strings.ToLower(label)
	var b strings.Builder
	lastSpace := true
	for _, r := range lower {
		if r == '✅' || r == '✔' || r == '☑' {
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

var jiraKeyExactPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]+-\d+$`)

func LooksLikeJiraKey(label string) bool {
	return jiraKeyExactPattern.MatchString(strings.TrimSpace(label))
}

func sameLabel(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func FindMapping(file MappingFile, label string, jiraKey *string) *Mapping {
	candidates := []string{}
	if jiraKey != nil && *jiraKey != "" {
		candidates = append(candidates, *jiraKey)
	}
	if label != "" {
		candidates = append(candidates, label)
	}
	for _, candidate := range candidates {
		for i := range file.Mappings {
			if sameLabel(file.Mappings[i].Label, candidate) {
				return &file.Mappings[i]
			}
		}
		normalized := NormalizeLabel(candidate)
		for i := range file.Mappings {
			if NormalizeLabel(file.Mappings[i].Label) == normalized {
				return &file.Mappings[i]
			}
		}
	}
	return nil
}

func DefaultJiraID(jiraKey *string) string {
	if jiraKey == nil {
		return ""
	}
	return *jiraKey
}

// ResolveDirectEntry resolves a direct entry. Precedence: explicit
// clientProject/phase on the entry win over label mappings, so callers who
// resolved the exact options via timesheet_projects/timesheet_phases never
// need a mappings file. Explicit entries are done by definition.
func ResolveDirectEntry(entry TimeEntryInput, file MappingFile, requireDone bool) PlannedEntry {
	jiraKey := extractJiraKey(entry.Label)
	if jiraKey == nil {
		jiraKey = extractJiraKey(entry.JiraID)
	}
	mapping := FindMapping(file, entry.Label, jiraKey)
	clientProject := strings.TrimSpace(entry.ClientProject)
	if clientProject == "" && mapping != nil {
		clientProject = mapping.ClientProject
	}
	phase := strings.TrimSpace(entry.Phase)
	if phase == "" && mapping != nil {
		phase = mapping.Phase
	}
	done := true
	if entry.Done != nil {
		done = *entry.Done
	}
	var hours *float64
	if entry.Hours > 0 {
		hours = floatPtr(entry.Hours)
	}
	jiraID := strings.TrimSpace(entry.JiraID)
	if jiraID == "" && mapping != nil {
		jiraID = mapping.JiraID
	}
	if jiraID == "" && jiraKey != nil {
		jiraID = *jiraKey
	}
	notes := strings.TrimSpace(entry.Notes)
	if notes == "" && mapping != nil {
		notes = mapping.Notes
	}
	description := strings.TrimSpace(entry.Description)
	if description == "" {
		description = entry.Label
	}

	warnings := []string{}
	if clientProject == "" || phase == "" {
		warnings = append(warnings, "No project/phase mapping found for this label.")
	}
	if hours == nil {
		warnings = append(warnings, "No valid hours specified for this entry.")
	}

	status := "ready"
	switch {
	case !done && requireDone:
		status = "skipped"
	case hours == nil:
		status = "missing-hours"
	case clientProject == "" || phase == "":
		status = "unmapped"
	}

	planned := PlannedEntry{
		Date:        entry.Date,
		Hours:       hours,
		Done:        done,
		Label:       entry.Label,
		JiraKey:     jiraKey,
		Description: description,
		JiraID:      strPtr(jiraID),
		Notes:       notes,
		Status:      status,
		Warnings:    warnings,
	}
	if clientProject != "" {
		planned.ClientProject = strPtr(clientProject)
	}
	if phase != "" {
		planned.Phase = strPtr(phase)
	}
	return planned
}

func UpsertMapping(file MappingFile, mapping Mapping) MappingFile {
	next := MappingFile{Version: 1, Mappings: append([]Mapping(nil), file.Mappings...)}
	mapping.Source = "manual"
	mapping.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	for i := range next.Mappings {
		if sameLabel(next.Mappings[i].Label, mapping.Label) {
			next.Mappings[i] = mapping
			return next
		}
	}
	next.Mappings = append(next.Mappings, mapping)
	return next
}

func RemoveMapping(file MappingFile, label string) (MappingFile, int) {
	normalized := NormalizeLabel(label)
	remaining := []Mapping{}
	removed := 0
	for _, m := range file.Mappings {
		if sameLabel(m.Label, label) || NormalizeLabel(m.Label) == normalized {
			removed++
			continue
		}
		remaining = append(remaining, m)
	}
	return MappingFile{Version: 1, Mappings: remaining}, removed
}
