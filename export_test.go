package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestExportFilteredList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "export") // created on first export
	m := newTestModel(t, 120, 40)
	m.exportDir = dir
	at := time.Date(2026, 12, 13, 14, 5, 9, 0, time.Local)
	m.now = func() time.Time { return at }

	m.store.Tasks[2].Important = true                       // Send neighbour notification
	m.store.Tasks[3].Description = "Fix *all* [the] _bugs_" // needs escaping
	press(m, "p", "j", "j", " ", "enter")                   // project Cabin Extension
	press(m, "t")

	path := filepath.Join(dir, "tasks-2026-12-13-140509.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("export not written: %v (status %q)", err, m.status)
	}
	want := "# Tasks\n\n" +
		"Exported 2026-12-13 14:05 — 2 of 12 tasks — project: Cabin Extension\n\n" +
		"- [ ] **Send neighbour notification** — _Cabin Extension_\n" +
		"- [ ] Fix \\*all\\* \\[the\\] \\_bugs\\_ — _Cabin Extension_\n"
	if string(data) != want {
		t.Errorf("export =\n%s\nwant\n%s", data, want)
	}
	if !strings.Contains(m.View(), "Exported 2 task(s) to") {
		t.Errorf("status = %q", m.status)
	}

	// A second export in the same second must not overwrite the first.
	press(m, "t")
	if !strings.HasPrefix(m.status, "Export failed") {
		t.Errorf("second export in the same second: status %q", m.status)
	}
	if again, _ := os.ReadFile(path); string(again) != want {
		t.Error("first export was overwritten")
	}

	// Done tasks are ticked; important done tasks are not bold.
	m.now = func() time.Time { return at.Add(time.Second) }
	press(m, "a", "d", "t")
	data, _ = os.ReadFile(filepath.Join(dir, "tasks-2026-12-13-140510.md"))
	if !strings.Contains(string(data), "3 of 12 tasks — done only") ||
		!strings.Contains(string(data), "- [x] Review section drawings A-301 to A-305 — _Harbour Office_") {
		t.Errorf("done-only export:\n%s", data)
	}
}

func TestExportDemoMode(t *testing.T) {
	m := newModel(demoStore())
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, "t")
	if m.status != "Export is not available in demo mode" {
		t.Errorf("status = %q", m.status)
	}
}

func TestExportDirConfig(t *testing.T) {
	home := t.TempDir()
	cfg, err := loadConfig(home)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ExportDir != filepath.Join(home, ".terminalgsd", "export") {
		t.Errorf("default ExportDir = %q", cfg.ExportDir)
	}
	os.WriteFile(configPath(home), []byte("export_dir = ~/Documents/Exports\n"), 0o644)
	if cfg, _ = loadConfig(home); cfg.ExportDir != filepath.Join(home, "Documents", "Exports") {
		t.Errorf("ExportDir = %q", cfg.ExportDir)
	}
}
