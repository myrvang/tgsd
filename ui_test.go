package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(m *model, keys ...string) {
	for _, k := range keys {
		m.Update(key(k))
	}
}

func typeText(m *model, s string) {
	for _, r := range s {
		press(m, string(r))
	}
}

func newTestModel(t *testing.T, w, h int) *model {
	t.Helper()
	m := newModel(demoStore())
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// checkFrame asserts the view fills the terminal exactly and never overflows.
func checkFrame(t *testing.T, m *model, w, h int) string {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != h {
		t.Errorf("view has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("line %d is %d cells wide, max %d: %q", i, lw, w, l)
		}
	}
	return view
}

func TestLayoutSizes(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}, {70, 22}, {200, 60}} {
		m := newTestModel(t, size[0], size[1])
		view := checkFrame(t, m, size[0], size[1])
		if size[0] == 120 {
			t.Log("\n" + view)
		}
		press(m, "p")
		checkFrame(t, m, size[0], size[1])
		press(m, "esc", "n")
		checkFrame(t, m, size[0], size[1])
	}
}

func TestFuzzySearch(t *testing.T) {
	m := newTestModel(t, 120, 40)
	press(m, "/")
	typeText(m, "tui")
	press(m, "enter")
	if len(m.visible) == 0 || m.selected().Description != "Build a TUI with Bubble Tea" {
		t.Fatalf("fuzzy search top hit = %+v", m.selected())
	}
	if len(m.visible) >= len(m.store.Tasks) {
		t.Errorf("search did not narrow the list: %d shown", len(m.visible))
	}
	press(m, "esc")
	if len(m.visible) != len(m.store.Tasks) {
		t.Errorf("esc did not clear search: %d shown", len(m.visible))
	}
}

func TestProjectFilter(t *testing.T) {
	m := newTestModel(t, 120, 40)

	press(m, "c") // categories are gone: c does nothing
	if m.mode != modeList {
		t.Fatal("c should no longer open a picker")
	}

	press(m, "p") // (none), Admin, Cabin Extension, Go, ...
	if !strings.Contains(m.View(), "Filter: projects") {
		t.Error("project picker modal not shown")
	}
	press(m, "j", " ", "j", " ", "enter")
	if len(m.visible) != 4 {
		t.Errorf("want 4 tasks in Admin + Cabin Extension, got %d", len(m.visible))
	}
	if !strings.Contains(m.View(), "Projects: 2 selected") {
		t.Error("filters box does not show the active projects")
	}

	press(m, "o")
	for _, i := range m.visible {
		if m.store.Tasks[i].Done {
			t.Error("open-only filter let through a done task")
		}
	}

	press(m, "a")
	if len(m.visible) != len(m.store.Tasks) {
		t.Errorf("a did not clear filters: %d shown", len(m.visible))
	}
}

func TestListFillsWidth(t *testing.T) {
	m := newTestModel(t, 120, 40)
	v := m.View()
	if strings.Contains(v, "Details") || strings.Contains(v, "Category") {
		t.Error("details pane or category column still shown")
	}
	lines := strings.Split(v, "\n")
	list := lines[headerH+topH] // top border of the task list
	if w := lipgloss.Width(list); w != 120 || !strings.HasSuffix(ansi.Strip(list), "╮") {
		t.Errorf("task list box is %d wide, want the full 120", w)
	}
}

func TestEditingPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "tasks.json")
	store, err := LoadStore(path, "")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(store)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	press(m, "n")
	typeText(m, "Call the plumber")
	press(m, "tab")
	typeText(m, "House")
	press(m, "enter") // enter on the last field saves

	if m.mode != modeList || len(store.Tasks) != 1 {
		t.Fatalf("task not created: mode=%d tasks=%d", m.mode, len(store.Tasks))
	}
	press(m, " ") // mark done

	reloaded, err := LoadStore(path, "")
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Tasks[0]
	if got.Description != "Call the plumber" || got.Project != "House" || !got.Done {
		t.Errorf("reloaded task = %+v", got)
	}

	press(m, "x", "y")
	if reloaded, _ = LoadStore(path, ""); len(reloaded.Tasks) != 0 {
		t.Errorf("delete not persisted: %d tasks", len(reloaded.Tasks))
	}
}

func TestArchive(t *testing.T) {
	dir := t.TempDir()
	path, donePath := filepath.Join(dir, "tasks.json"), filepath.Join(dir, "archive", "done.json")
	store, err := LoadStore(path, donePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"one", "two", "three", "four"} {
		store.Add(Task{Description: d})
	}
	m := newModel(store)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	press(m, "A") // nothing done yet
	if m.mode != modeList || !strings.Contains(m.View(), "No completed tasks") {
		t.Error("archive with nothing done should only show a message")
	}

	press(m, " ", "j", "j", " ") // complete "one" and "three"
	press(m, "A", "n")           // cancel
	if len(store.Tasks) != 4 {
		t.Fatal("cancelled archive removed tasks")
	}
	press(m, "A")
	checkFrame(t, m, 120, 40)
	press(m, "y")

	readDone := func() []Task {
		var a struct {
			Tasks []Task `json:"tasks"`
		}
		data, err := os.ReadFile(donePath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &a); err != nil {
			t.Fatal(err)
		}
		return a.Tasks
	}
	if got := readDone(); len(got) != 2 || got[0].Description != "one" || got[1].Description != "three" || !got[0].Done {
		t.Errorf("done file = %+v", got)
	}
	reloaded, _ := LoadStore(path, donePath)
	if len(reloaded.Tasks) != 2 || reloaded.Tasks[0].Description != "two" || reloaded.Tasks[1].Description != "four" {
		t.Errorf("tasks file after archive = %+v", reloaded.Tasks)
	}
	if m.selected() == nil || m.selected().Description != "four" {
		t.Errorf("selection after archive = %+v", m.selected())
	}

	// A second archive appends rather than overwrites.
	press(m, " ", "A", "y")
	if got := readDone(); len(got) != 3 || got[2].Description != "four" {
		t.Errorf("done file after second archive = %+v", got)
	}
	if len(store.Tasks) != 1 {
		t.Errorf("%d tasks left, want 1", len(store.Tasks))
	}
}

func TestProgressHeader(t *testing.T) {
	m := newTestModel(t, 120, 40) // demo: 3 of 12 done
	v := m.View()
	for _, want := range []string{"25% Complete (3/12)", "Progress: ████████░░░░░░░░░░░░░░░░░░░░░░░░ 25%    |    Showing 12 of 12 tasks    |    9 open tasks"} {
		if !strings.Contains(v, want) {
			t.Errorf("header missing %q", want)
		}
	}
	press(m, "p", "j", "j", "j", " ", "enter") // filter to project Go: 2 tasks
	if v := m.View(); !strings.Contains(v, "Showing 2 of 12 tasks") || !strings.Contains(v, "(3/12)") {
		t.Error("filtering should change the shown count but not the completion")
	}

	empty := newModel(&Store{NextID: 1})
	empty.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if !strings.Contains(empty.View(), "0% Complete (0/0)") {
		t.Error("empty store header wrong")
	}
}

// Files written by older versions have category and note fields. They must
// load, and archiving must not strip them from entries already in done.json.
func TestOldFormatFiles(t *testing.T) {
	dir := t.TempDir()
	path, donePath := filepath.Join(dir, "tasks.json"), filepath.Join(dir, "done.json")
	os.WriteFile(path, []byte(`{"next_id":3,"tasks":[
		{"id":1,"description":"old open","category":"Work","project":"P","note":"n1","done":false},
		{"id":2,"description":"old done","category":"Home","project":"","note":"n2","done":true}]}`), 0o644)
	os.WriteFile(donePath, []byte(`{"tasks":[{"id":9,"description":"archived","category":"Keep","note":"keep me","done":true}]}`), 0o644)

	store, err := LoadStore(path, donePath)
	if err != nil || len(store.Tasks) != 2 || store.Tasks[0].Project != "P" {
		t.Fatalf("old file did not load: %v %+v", err, store)
	}
	if _, err := store.Archive(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(donePath)
	for _, want := range []string{`"keep me"`, `"Keep"`, `"old done"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("done.json lost %s:\n%s", want, data)
		}
	}
}

func TestStatsRemovedFromFooter(t *testing.T) {
	m := newTestModel(t, 140, 40)
	if v := m.View(); strings.Contains(v, " Tasks |") || strings.Contains(v, "Projects\n") {
		t.Error("old stats line still shown under the list")
	}
	press(m, " ") // complete a task: open count drops
	if !strings.Contains(m.View(), "8 open tasks") {
		t.Error("open count did not update")
	}
	press(m, "x")
	if !strings.Contains(m.View(), "Press y to confirm") {
		t.Error("delete confirmation should still appear under the list")
	}
}

func TestProjectColumnAlignsWithFilters(t *testing.T) {
	for _, w := range []int{70, 110, 160} {
		m := newTestModel(t, w, 40)
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		filterText := strings.Index(lines[headerH+1], "None")
		header := lines[headerH+topH+1]
		proj := strings.Index(header, "Project")
		// Compare display columns, not bytes (box characters are multi-byte).
		col := func(s string, i int) int { return lipgloss.Width(s[:i]) }
		if col(header, proj) != col(lines[headerH+1], filterText) {
			t.Errorf("width %d: Project at column %d, filter text at %d", w, col(header, proj), col(lines[headerH+1], filterText))
		}
		checkFrame(t, m, w, 40)
	}
}

func TestFooterSpacing(t *testing.T) {
	m := newTestModel(t, 140, 30)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	n := len(lines)
	// list border, one blank (message) line, 4 command lines, one blank line
	if !strings.HasPrefix(lines[n-7], "╰") || strings.TrimSpace(lines[n-6]) != "" ||
		!strings.Contains(lines[n-5], "General") || !strings.Contains(lines[n-2], "Commands") ||
		strings.TrimSpace(lines[n-1]) != "" {
		t.Errorf("footer layout wrong:\n%s", strings.Join(lines[n-8:], "\n"))
	}
}

func TestDoneTickIsGreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	m := newTestModel(t, 120, 40) // task 2 is done, cursor on task 1
	v := m.View()
	green := "\x1b[38;2;163;225;181m✓"
	if !strings.Contains(v, green) {
		t.Error("done tick is not drawn in #A3E1B5")
	}
	if strings.Count(v, green) != 3 {
		t.Errorf("want 3 green ticks (one per done task), got %d", strings.Count(v, green))
	}
	if strings.Contains(v, "38;2;163;225;181m[") || strings.Contains(v, "38;2;163;225;181m✓]") {
		t.Error("only the tick should be green, not the brackets")
	}
	press(m, "j") // select the done task: tick turns dark green on white
	if !strings.Contains(m.View(), "38;2;47;121;73") {
		t.Error("selected done row should use the darker tick")
	}
	checkFrame(t, m, 120, 40)
}

func TestImportantPinnedAndStyled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	store, _ := LoadStore(path, "")
	for _, d := range []string{"alpha +A", "bravo +B", "charlie +A", "delta +A"} {
		runAdd(store, []string{d})
	}
	m := newModel(store)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	order := func() string {
		var s []string
		for _, i := range m.visible {
			s = append(s, m.store.Tasks[i].Description)
		}
		return strings.Join(s, ",")
	}

	press(m, "G", "i") // flag delta: it moves to the top and stays selected
	if order() != "delta,alpha,bravo,charlie" || m.selected().Description != "delta" {
		t.Fatalf("after flagging delta: %s (selected %s)", order(), m.selected().Description)
	}
	press(m, "j", "j", "i") // flag bravo: pinned tasks follow the sort order
	if order() != "bravo,delta,alpha,charlie" {
		t.Errorf("after flagging bravo: %s", order())
	}

	// Still pinned in a filtered list and in sorted order.
	press(m, "p", " ", "enter") // project A only
	if order() != "delta,alpha,charlie" {
		t.Errorf("filtered: %s", order())
	}
	press(m, "a", "S") // reverse sort
	if order() != "delta,bravo,charlie,alpha" {
		t.Errorf("reversed: %s", order())
	}

	// Saved to disk.
	reloaded, _ := LoadStore(path, "")
	n := 0
	for _, x := range reloaded.Tasks {
		if x.Important {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d important tasks on disk, want 2", n)
	}

	// A completed important task loses its pin; un-completing restores it.
	press(m, "S", "g") // back to normal order, cursor on bravo
	press(m, " ")
	if order() != "delta,alpha,bravo,charlie" {
		t.Errorf("after completing bravo: %s", order())
	}
	press(m, " ") // cursor stayed on bravo: un-complete pins it again
	if order() != "bravo,delta,alpha,charlie" {
		t.Errorf("after un-completing bravo: %s", order())
	}

	// Bold and bright when not selected.
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	press(m, "G")
	for _, l := range strings.Split(m.View(), "\n") {
		if strings.Contains(l, "delta") && !strings.Contains(l, "1;38;2;255;255;255m") {
			t.Error("important row is not bold white")
		}
		if strings.Contains(l, "alpha") && strings.Contains(l, "1;38;2;255;255;255m") {
			t.Error("normal row should not be bold white")
		}
	}
}
