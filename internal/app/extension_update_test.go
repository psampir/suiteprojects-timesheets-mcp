package app

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	extensionfs "github.com/psampir/suiteprojects-timesheets-mcp/internal/extension"
)

func extUpdateTestConfig(t *testing.T) (*AppConfig, string) {
	t.Helper()
	dir := t.TempDir()
	cfg, err := loadConfig(&AppConfig{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return cfg, filepath.Join(dir, "extension")
}

func embeddedManifestBytes(t *testing.T) []byte {
	t.Helper()
	data, err := extensionfs.FS.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func embeddedVersionForTest(t *testing.T) string {
	t.Helper()
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(embeddedManifestBytes(t), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version == "" {
		t.Fatal("embedded manifest has no version")
	}
	return manifest.Version
}

func assertExtensionMatchesEmbedded(t *testing.T, dest string) {
	t.Helper()
	if err := fs.WalkDir(extensionfs.FS, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		want, err := extensionfs.FS.ReadFile(p)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(p)))
		if err != nil {
			t.Errorf("embedded file %s missing after refresh: %v", p, err)
			return nil
		}
		if string(got) != string(want) {
			t.Errorf("file %s does not match the embedded copy after refresh", p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Nothing stale may linger beyond the provision file written on top.
	if err := filepath.WalkDir(dest, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dest, p)
		if err != nil {
			return err
		}
		if rel == "provision.json" {
			return nil
		}
		if _, err := extensionfs.FS.ReadFile(filepath.ToSlash(rel)); err != nil {
			t.Errorf("unexpected extra file after refresh: %s", rel)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func assertProvisionTokenMatchesBridgeToken(t *testing.T, cfg *AppConfig, dest string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dest, "provision.json"))
	if err != nil {
		t.Fatal(err)
	}
	var provision struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &provision); err != nil {
		t.Fatal(err)
	}
	tokenData, err := os.ReadFile(filepath.Join(cfg.DataDir, "bridge-token"))
	if err != nil {
		t.Fatal(err)
	}
	if provision.Token == "" || provision.Token != strings.TrimSpace(string(tokenData)) {
		t.Errorf("provision token does not match the bridge token file")
	}
}

func TestEnsureExtensionUpToDateMissingFolderExtractsAndProvisions(t *testing.T) {
	cfg, dest := extUpdateTestConfig(t)
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("precondition failed: extension folder should be missing, stat err = %v", err)
	}
	updated, err := ensureExtensionUpToDate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Errorf("expected an update for a missing extension folder")
	}
	assertExtensionMatchesEmbedded(t, dest)
	assertProvisionTokenMatchesBridgeToken(t, cfg, dest)
}

func TestEnsureExtensionUpToDateStaleVersionGetsReplaced(t *testing.T) {
	cfg, dest := extUpdateTestConfig(t)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	staleManifest := []byte(`{"version":"0.0.0-stale"}`)
	if err := os.WriteFile(filepath.Join(dest, "manifest.json"), staleManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	// A sentinel at an embedded path must be overwritten, and a stale extra
	// file with no embedded counterpart must disappear.
	if err := os.WriteFile(filepath.Join(dest, "popup.js"), []byte("stale sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "stale-extra.js"), []byte("stale extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	updated, err := ensureExtensionUpToDate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Errorf("expected an update for a stale manifest version")
	}
	assertExtensionMatchesEmbedded(t, dest)
	assertProvisionTokenMatchesBridgeToken(t, cfg, dest)
}

func TestEnsureExtensionUpToDateCurrentVersionIsNoOp(t *testing.T) {
	cfg, dest := extUpdateTestConfig(t)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "manifest.json"), embeddedManifestBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	// Sentinels at an embedded path, as an extra file, and in the provision
	// file must all survive: any re-extract or re-provision would change
	// at least one of them. The provision sentinel is a fake test value.
	sentinels := map[string]string{
		"popup.js":       "sentinel popup content\n",
		"keep-me.txt":    "sentinel extra content\n",
		"provision.json": "{\"token\":\"sentinel-token\"}\n",
	}
	for name, content := range sentinels {
		if err := os.WriteFile(filepath.Join(dest, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	updated, err := ensureExtensionUpToDate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if updated {
		t.Errorf("expected no update when the folder version matches the embedded version %s", embeddedVersionForTest(t))
	}
	for name, content := range sentinels {
		data, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil {
			t.Errorf("sentinel file %s missing after no-op check: %v", name, err)
			continue
		}
		if string(data) != content {
			t.Errorf("sentinel file %s changed during a no-op check", name)
		}
	}
}

func TestEnsureExtensionUpToDateProvisionTokenMatchesBridgeTokenFile(t *testing.T) {
	cfg, dest := extUpdateTestConfig(t)
	// Seed an existing bridge token file with a fake test value. The refresh
	// must adopt it into provision.json and leave the file itself unchanged.
	seeded := "seeded-test-token"
	if err := os.WriteFile(filepath.Join(cfg.DataDir, "bridge-token"), []byte(seeded+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	updated, err := ensureExtensionUpToDate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Errorf("expected an update for a missing extension folder")
	}
	assertProvisionTokenMatchesBridgeToken(t, cfg, dest)
	tokenData, err := os.ReadFile(filepath.Join(cfg.DataDir, "bridge-token"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(tokenData)) != seeded {
		t.Errorf("bridge token file changed during refresh")
	}
}
