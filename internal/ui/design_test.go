package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The look comes from the PK95 design: colors have one name each (resources/css/app.css) and switch between light
// and dark by themselves. A numbered Tailwind color, a "dark:" or a color code in a page would not follow it.
func TestPagesUseTheColorsOfTheDesign(t *testing.T) {
	forbidden := regexp.MustCompile(`\b(bg|text|border|ring|fill|stroke|divide|from|to|outline|accent)-(gray|slate|zinc|neutral|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|pink|rose|cerulean)-\d{2,3}\b|\bdark:|#[0-9a-fA-F]{6}\b`)
	files := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "demo" { // pages of made-up servers, not of Core
			return fs.SkipDir
		}
		page := strings.HasSuffix(path, ".templ") || strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_templ.go") && !strings.HasSuffix(path, "_test.go")
		if d.IsDir() || !page {
			return nil
		}
		files++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if found := forbidden.FindString(line); found != "" {
				t.Errorf("%s:%d: %s gehört nicht zum PK95 Design", path, i+1, found)
			}
		}
		return nil
	})
	if err != nil || files < 50 {
		t.Fatalf("%d Dateien geprüft: %v", files, err)
	}
}
