package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteProvisionFile(t *testing.T) {
	t.Setenv("SUITEPROJECTS_BRIDGE_PORT", "37431")
	t.Setenv("SUITEPROJECTS_DAEMON_PORT", "37432")
	dir := t.TempDir()
	cfg, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	extDir := filepath.Join(dir, "extension")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeProvisionFile(extDir, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(extDir, "provision.json"))
	if err != nil {
		t.Fatal(err)
	}
	var provision struct {
		Port       int    `json:"port"`
		DaemonPort int    `json:"daemonPort"`
		Token      string `json:"token"`
	}
	if err := json.Unmarshal(data, &provision); err != nil {
		t.Fatal(err)
	}
	if provision.Port != 37431 || provision.DaemonPort != 37432 {
		t.Errorf("unexpected ports in provision: %+v", provision)
	}
	if provision.Token == "" || provision.Token != EnsureBridgeToken(cfg) {
		t.Errorf("provision token does not match the bridge token file")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(extDir, "provision.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("provision.json mode = %v, want 0600", info.Mode().Perm())
		}
	}
}
