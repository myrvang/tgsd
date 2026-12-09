package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestParseAdd(t *testing.T) {
	cases := []struct {
		args      []string
		desc, prj string
	}{
		{[]string{"Buy", "milk", "+Groceries"}, "Buy milk", "Groceries"},
		{[]string{"+Work", "Review", "drawings"}, "Review drawings", "Work"},
		{[]string{"Review drawings +Harbour"}, "Review drawings", "Harbour"},
		{[]string{"Review", "drawings", "+Harbour Office"}, "Review drawings", "Harbour Office"},
		{[]string{"Email", "a@b.com", "about", "C++"}, "Email a@b.com about C++", ""},
		{[]string{"Ping", "@Work", "+", "thing"}, "Ping @Work + thing", ""},
		{[]string{"Plain", "task"}, "Plain task", ""},
	}
	for _, c := range cases {
		got, err := parseAdd(c.args)
		if err != nil {
			t.Errorf("%q: %v", c.args, err)
			continue
		}
		if got.Description != c.desc || got.Project != c.prj {
			t.Errorf("%q: got %q +%q, want %q +%q", c.args, got.Description, got.Project, c.desc, c.prj)
		}
	}
	if _, err := parseAdd([]string{"+Office"}); err == nil {
		t.Error("a project without a description should be an error")
	}
}

func TestParseAddImportant(t *testing.T) {
	cases := []struct {
		args      []string
		desc, prj string
		important bool
	}{
		{[]string{"Renew", "passport", "!"}, "Renew passport", "", true},
		{[]string{"!", "Call", "Bob", "+Office"}, "Call Bob", "Office", true},
		{[]string{"Fix the gate +House !"}, "Fix the gate", "House", true},
		{[]string{"Ship", "it", "now!"}, "Ship it now!", "", false},
		{[]string{"Plain", "task"}, "Plain task", "", false},
	}
	for _, c := range cases {
		got, err := parseAdd(c.args)
		if err != nil {
			t.Errorf("%q: %v", c.args, err)
			continue
		}
		if got.Description != c.desc || got.Project != c.prj || got.Important != c.important {
			t.Errorf("%q: got %q +%q important=%v", c.args, got.Description, got.Project, got.Important)
		}
	}
	if _, err := parseAdd([]string{"!", "+Office"}); err == nil {
		t.Error("! and a project without a description should be an error")
	}
}

func TestRunAddMatchesExistingCase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	store, _ := LoadStore(path, "")
	store.Add(Task{Description: "old", Project: "Harbour Office"})
	store.Save()

	msg, err := runAdd(store, []string{"New", "one", "+harbour office"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "Added task 2") {
		t.Errorf("message = %q", msg)
	}
	reloaded, _ := LoadStore(path, "")
	got := reloaded.Tasks[1]
	if got.Project != "Harbour Office" || got.CreatedAt.IsZero() {
		t.Errorf("added task = %+v", got)
	}
}

// A task added from the command line while the TUI is open must survive the
// TUI's next save and show up in its list.
func TestAddWhileTUIOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	tuiStore, _ := LoadStore(path, "")
	tuiStore.Add(Task{Description: "first"})
	tuiStore.Add(Task{Description: "second"})
	tuiStore.Save()

	m := newModel(tuiStore)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	press(m, "x", "y") // delete "first" in the TUI (saved)

	time.Sleep(10 * time.Millisecond) // make sure the mtime moves
	cliStore, _ := LoadStore(path, "")
	if _, err := runAdd(cliStore, []string{"from", "cli", "+Home"}); err != nil {
		t.Fatal(err)
	}

	// TUI creates a task before noticing the file changed: same ID as the CLI one.
	press(m, "n")
	typeText(m, "from tui")
	press(m, "ctrl+s")

	disk, _ := LoadStore(path, "")
	var descs []string
	ids := map[int]bool{}
	for _, x := range disk.Tasks {
		descs = append(descs, x.Description)
		if ids[x.ID] {
			t.Errorf("duplicate ID %d", x.ID)
		}
		ids[x.ID] = true
	}
	if strings.Join(descs, ",") != "second,from tui,from cli" {
		t.Errorf("tasks on disk = %v", descs)
	}

	// Polling picks up a later CLI add without any save from the TUI.
	time.Sleep(10 * time.Millisecond)
	cliStore, _ = LoadStore(path, "")
	runAdd(cliStore, []string{"another"})
	m.Update(reloadTick{})
	if len(m.store.Tasks) != 4 || !strings.Contains(m.View(), "another") {
		t.Errorf("TUI did not reload: %d tasks", len(m.store.Tasks))
	}
}
