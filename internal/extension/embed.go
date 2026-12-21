// Package extensionfs embeds the Chromium browser extension (plain JS) in
// the binary so a single downloaded executable is self-contained: `setup`
// extracts it to a folder the user loads unpacked in their browser.
package extensionfs

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed *.js
//go:embed *.json
//go:embed *.html
//go:embed *.css
//go:embed icons
var FS embed.FS

// Extract copies the embedded extension tree to dest (creating directories),
// overwriting existing files.
func Extract(dest string) error {
	return fs.WalkDir(FS, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(dest, p), 0o755)
		}
		data, err := FS.ReadFile(p)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, p)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
