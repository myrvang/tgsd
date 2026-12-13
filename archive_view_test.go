package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestArchiveViewIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	donePath := filepath.Join(dir, "done.json")
	// Old-format entries (category, note) must load and stay untouched.
	orig := `{
  "tasks": [
    {"id": 3, "description": "Old task", "project": "Admin", "category": "Work", "note": "keep me", "done": true, "created_at": "2026-01-01T10:00:00Z"},
    {"id": 7, "description": "Send drawings", "project": "Harbour Office", "done": true, "created_at": "2026-02-01T10:00:00Z"}
  ]
}`
	if err := os.WriteFile(donePath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := LoadArchive(donePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.Tasks) != 2 || !store.ReadOnly() {
		t.Fatalf("loaded %d tasks, read-only %v", len(store.Tasks), store.ReadOnly())
	}

	m := newModel(store)
	m.exportDir = filepath.Join(dir, "export")
	m.now = func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local) }
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	view := ansi.Strip(checkFrame(t, m, 120, 40))
	for _, want := range []string{"Archive: 2 completed tasks (read-only)", "Old task", "Send drawings", "t: export"} {
		if !strings.Contains(view, want) {
			t.Errorf("view is missing %q", want)
		}
	}
	if strings.Contains(view, "toggle done") {
		t.Error("archive footer still lists editing commands")
	}

	for _, k := range []string{" ", "i", "x", "A", "n", "e"} {
		press(m, k)
		if m.mode != modeList || m.status != "The archive is read-only" {
			t.Errorf("key %q: mode %v, status %q", k, m.mode, m.status)
		}
	}
	if !m.store.Tasks[0].Done || m.store.Tasks[0].Important {
		t.Error("archived task was changed")
	}
	if err := m.store.Save(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(donePath); string(data) != orig {
		t.Errorf("done file was rewritten:\n%s", data)
	}

	// Search and export still work.
	press(m, "/")
	typeText(m, "drawings")
	press(m, "enter", "t")
	data, err := os.ReadFile(filepath.Join(dir, "export", "archive-2026-12-13-090000.md"))
	if err != nil {
		t.Fatalf("export: %v (status %q)", err, m.status)
	}
	if md := string(data); !strings.HasPrefix(md, "# Archived tasks\n") ||
		!strings.Contains(md, "- [x] Send drawings") || strings.Contains(md, "Old task") {
		t.Errorf("unexpected export:\n%s", md)
	}
}

func TestArchiveViewMissingFile(t *testing.T) {
	store, err := LoadArchive(filepath.Join(t.TempDir(), "done.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(store)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if v := ansi.Strip(checkFrame(t, m, 80, 24)); !strings.Contains(v, "Archive: 0 completed tasks") {
		t.Error("empty archive header missing")
	}
}
