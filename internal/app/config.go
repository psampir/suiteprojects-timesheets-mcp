package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type SourceType string

const (
	SourceNone SourceType = "none"
	SourceJSON SourceType = "json"
)

type AppConfig struct {
	SourcePath   string     `json:"sourcePath"`
	SourceType   SourceType `json:"sourceType"`
	WeekStartsOn int        `json:"weekStartsOn"`
	SiteOrigin   string     `json:"siteOrigin,omitempty"`
	DataDir      string     `json:"dataDir"`
	MappingsPath string     `json:"mappingsPath"`
	LogsDir      string     `json:"logsDir"`
	ConfigPath   string     `json:"configPath"`
}

// FileConfig mirrors config.json on disk. NotePath is the legacy key written
// by older versions; it is read for migration but never written again.
type FileConfig struct {
	SourcePath   string `json:"sourcePath,omitempty"`
	NotePath     string `json:"notePath,omitempty"`
	SourceType   string `json:"sourceType,omitempty"`
	WeekStartsOn any    `json:"weekStartsOn,omitempty"`
	SiteOrigin   string `json:"siteOrigin,omitempty"`
}

var weekStartNames = map[string]int{
	"sun": 0, "sunday": 0,
	"mon": 1, "monday": 1,
	"tue": 2, "tuesday": 2,
	"wed": 3, "wednesday": 3,
	"thu": 4, "thursday": 4,
	"fri": 5, "friday": 5,
	"sat": 6, "saturday": 6,
}

func parseWeekStartsOn(value any) (int, bool) {
	switch v := value.(type) {
	case nil:
		return 0, false
	case float64:
		if v == float64(int(v)) && v >= 0 && v <= 6 {
			return int(v), true
		}
		return 0, false
	case string:
		if v == "" {
			return 0, false
		}
		if named, ok := weekStartNames[strings.ToLower(strings.TrimSpace(v))]; ok {
			return named, true
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil && n >= 0 && n <= 6 {
			return n, true
		}
		return 0, false
	}
	return 0, false
}

func weekStartName(day int) string {
	names := []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
	if day >= 0 && day < len(names) {
		return names[day]
	}
	return "saturday"
}

// ExpandPath expands a leading ~ and %VAR% / $VAR references.
func expandPath(input string) string {
	expanded := strings.TrimSpace(input)
	home, _ := os.UserHomeDir()
	if expanded == "~" {
		expanded = home
	} else if strings.HasPrefix(expanded, "~/") || strings.HasPrefix(expanded, "~\\") {
		expanded = filepath.Join(home, expanded[2:])
	}
	expanded = expandEnvRefs(expanded)
	return expanded
}

func expandEnvRefs(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '%' {
			end := strings.IndexByte(s[i+1:], '%')
			if end >= 0 {
				name := s[i+1 : i+1+end]
				if name != "" {
					b.WriteString(os.Getenv(name))
					i += end + 2
					continue
				}
			}
		}
		if c == '$' && i+1 < len(s) {
			j := i + 1
			for j < len(s) && (s[j] == '_' || (s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= 'a' && s[j] <= 'z') || (s[j] >= '0' && s[j] <= '9')) {
				j++
			}
			if j > i+1 {
				b.WriteString(os.Getenv(s[i+1 : j]))
				i = j
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func readFileConfig(configPath string) (FileConfig, error) {
	var fc FileConfig
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fc, nil
		}
		return fc, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return fc, nil
	}
	if err := json.Unmarshal(data, &fc); err != nil {
		return fc, fmt.Errorf("config file is not valid JSON: %s. Fix it or delete it and run \"suiteprojects-timesheets setup\"", configPath)
	}
	return fc, nil
}

func writeConfigFile(configPath string, patch FileConfig) (FileConfig, error) {
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return patch, err
	}
	existing, err := readFileConfig(configPath)
	if err != nil {
		return patch, err
	}
	next := existing
	if patch.SourcePath != "" {
		next.SourcePath = patch.SourcePath
	}
	if patch.SourceType != "" {
		next.SourceType = patch.SourceType
	}
	if patch.WeekStartsOn != nil {
		next.WeekStartsOn = patch.WeekStartsOn
	}
	if patch.SiteOrigin != "" {
		next.SiteOrigin = patch.SiteOrigin
	}
	next.NotePath = "" // legacy key: migrate on write, never persist it again
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return next, err
	}
	if err := os.WriteFile(configPath, append(data, '\n'), 0o644); err != nil {
		return next, err
	}
	return next, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadConfig(overrides *AppConfig) (*AppConfig, error) {
	home, _ := os.UserHomeDir()
	dataDir := envOr("SUITEPROJECTS_DATA_DIR", filepath.Join(home, ".suiteprojects-mcp"))
	if overrides != nil && overrides.DataDir != "" {
		dataDir = overrides.DataDir
	}
	configPath := filepath.Join(dataDir, "config.json")
	fileConfig, err := readFileConfig(configPath)
	if err != nil {
		return nil, err
	}

	envSourcePath := os.Getenv("TIMESHEET_SOURCE_PATH")
	if envSourcePath == "" {
		envSourcePath = os.Getenv("TIMESHEET_NOTE_PATH") // legacy alias
	}
	fileSourcePath := fileConfig.SourcePath
	if fileSourcePath == "" {
		fileSourcePath = fileConfig.NotePath // legacy key
	}
	explicitSourcePath := ""
	switch {
	case overrides != nil && overrides.SourcePath != "":
		explicitSourcePath = overrides.SourcePath
	case envSourcePath != "":
		explicitSourcePath = expandPath(envSourcePath)
	case fileSourcePath != "":
		explicitSourcePath = expandPath(fileSourcePath)
	}
	sourcePath := explicitSourcePath
	if sourcePath == "" {
		sourcePath = filepath.Join(dataDir, "entries.json")
	}

	sourceType := SourceNone
	wanted := ""
	if overrides != nil && overrides.SourceType != "" {
		wanted = string(overrides.SourceType)
	} else if v := os.Getenv("TIMESHEET_SOURCE_TYPE"); v != "" {
		wanted = v
	} else {
		wanted = fileConfig.SourceType
	}
	switch wanted {
	case "none":
		sourceType = SourceNone
	case "json":
		sourceType = SourceJSON
	default:
		if explicitSourcePath != "" {
			sourceType = SourceJSON
		}
	}

	weekStartsOn := 6
	if v, ok := parseWeekStartsOn(fileConfig.WeekStartsOn); ok {
		weekStartsOn = v
	}
	if v, ok := parseWeekStartsOn(os.Getenv("SUITEPROJECTS_WEEK_START")); ok {
		weekStartsOn = v
	}
	// Note: overrides.WeekStartsOn is intentionally not consulted — a zero
	// value cannot be distinguished from "unset" (Sunday is a valid value),
	// and no caller needs to override it programmatically.

	siteOrigin := fileConfig.SiteOrigin
	if v := os.Getenv("SUITEPROJECTS_SITE_ORIGIN"); v != "" {
		siteOrigin = v
	}
	if overrides != nil && overrides.SiteOrigin != "" {
		siteOrigin = overrides.SiteOrigin
	}

	config := &AppConfig{
		SourcePath:   sourcePath,
		SourceType:   sourceType,
		WeekStartsOn: weekStartsOn,
		SiteOrigin:   siteOrigin,
		DataDir:      dataDir,
		MappingsPath: envOr("SUITEPROJECTS_MAPPINGS", filepath.Join(dataDir, "mappings.json")),
		LogsDir:      envOr("SUITEPROJECTS_LOGS", filepath.Join(dataDir, "logs")),
		ConfigPath:   configPath,
	}
	if overrides != nil && overrides.MappingsPath != "" {
		config.MappingsPath = overrides.MappingsPath
	}
	if overrides != nil && overrides.LogsDir != "" {
		config.LogsDir = overrides.LogsDir
	}
	for _, dir := range []string{config.DataDir, filepath.Dir(config.MappingsPath), config.LogsDir} {
		if dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
	}
	return config, nil
}

func bridgePort() int {
	if v := os.Getenv("SUITEPROJECTS_BRIDGE_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 37421
}

func daemonPort() int {
	if v := os.Getenv("SUITEPROJECTS_DAEMON_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 37422
}
