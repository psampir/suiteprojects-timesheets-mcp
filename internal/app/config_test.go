package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigDefaultsToFileless(t *testing.T) {
	t.Setenv("TIMESHEET_SOURCE_PATH", "")
	t.Setenv("TIMESHEET_NOTE_PATH", "")
	t.Setenv("TIMESHEET_SOURCE_TYPE", "")
	dir := t.TempDir()
	cfg, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SourceType != SourceNone {
		t.Errorf("expected source none, got %s", cfg.SourceType)
	}
	if cfg.WeekStartsOn != 6 {
		t.Errorf("expected weekStartsOn 6, got %d", cfg.WeekStartsOn)
	}
}

func TestConfigFileJSONSource(t *testing.T) {
	dir := t.TempDir()
	home, _ := os.UserHomeDir()
	if _, err := writeConfigFile(filepath.Join(dir, "config.json"), FileConfig{
		SourceType:   "json",
		SourcePath:   "~/entries/week.json",
		WeekStartsOn: "monday",
		SiteOrigin:   "https://tenant.example.com",
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SourceType != SourceJSON {
		t.Errorf("expected json source, got %s", cfg.SourceType)
	}
	if cfg.SourcePath != filepath.Join(home, "entries/week.json") {
		t.Errorf("unexpected sourcePath %s", cfg.SourcePath)
	}
	if cfg.WeekStartsOn != 1 || cfg.SiteOrigin != "https://tenant.example.com" {
		t.Errorf("unexpected week/site: %+v", cfg)
	}
}

func TestConfigEnvWinsOverFile(t *testing.T) {
	dir := t.TempDir()
	home, _ := os.UserHomeDir()
	if _, err := writeConfigFile(filepath.Join(dir, "config.json"), FileConfig{SourcePath: "~/from-config.json"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TIMESHEET_SOURCE_PATH", "~/from-env.json")
	cfg, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SourcePath != filepath.Join(home, "from-env.json") {
		t.Errorf("env should win, got %s", cfg.SourcePath)
	}
}

func TestExpandPath(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := expandPath("~/a/b.json"); got != filepath.Join(home, "a/b.json") {
		t.Errorf("tilde expansion failed: %s", got)
	}
	t.Setenv("MY_ENTRIES_DIR", "/tmp/notes")
	if got := expandPath("$MY_ENTRIES_DIR/x.json"); got != "/tmp/notes/x.json" {
		t.Errorf("$VAR expansion failed: %s", got)
	}
	if got := expandPath("%MY_ENTRIES_DIR%/x.json"); got != "/tmp/notes/x.json" {
		t.Errorf("%%VAR%% expansion failed: %s", got)
	}
}

func TestParseWeekStartsOn(t *testing.T) {
	cases := []struct {
		in   any
		want int
		ok   bool
	}{
		{"sat", 6, true},
		{"Monday", 1, true},
		{float64(0), 0, true},
		{"nope", 0, false},
		{float64(9), 0, false},
	}
	for _, tc := range cases {
		got, ok := parseWeekStartsOn(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseWeekStartsOn(%v) = %d,%v want %d,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if !strings.HasPrefix(weekStartName(1), "monday") {
		t.Errorf("weekStartName(1) unexpected")
	}
}
