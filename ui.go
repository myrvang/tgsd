package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sahilm/fuzzy"
)

type mode int

const (
	modeList mode = iota
	modeSearch
	modePicker
	modeForm
	modeConfirm
)

type sortColumn int

const (
	sortCreated sortColumn = iota
	sortStatus
	sortDescription
	sortProject
	sortCount
)

type statusFilter int

const (
	statusAll statusFilter = iota
	statusOpen
	statusDone
)

// Form field indexes.
const (
	fieldDescription = iota
	fieldProject
	fieldCount
)

type model struct {
	store         *Store
	width, height int
	mode          mode
	status        string // one-shot message shown in the stats line

	search  textinput.Model
	visible []int // indexes into store.Tasks, in display order
	cursor  int
	offset  int

	sortCol  sortColumn
	sortDesc bool

	projFilter   map[string]bool
	statusFilter statusFilter

	pickItems  []string
	pickCounts map[string]int
	pickCursor int

	inputs    [fieldCount]textinput.Model
	formField int
	editID    int // 0 = new task

	confirmArchive bool // modeConfirm is for archive rather than delete

	exportDir string // where t writes Markdown exports; empty in demo mode
	now       func() time.Time
}

func newModel(store *Store) *model {
	search := textinput.New()
	search.Prompt = "/ "
	search.Placeholder = "Search tasks..."
	search.PromptStyle = lipgloss.NewStyle().Foreground(colText)
	search.PlaceholderStyle = lipgloss.NewStyle().Foreground(colDim)

	m := &model{
		store:      store,
		search:     search,
		projFilter: map[string]bool{},
	}
	for i := range m.inputs {
		in := textinput.New()
		in.Prompt = "> "
		in.PromptStyle = lipgloss.NewStyle().Foreground(colDim)
		m.inputs[i] = in
	}
	m.inputs[fieldDescription].Placeholder = "What needs to be done?"
	m.inputs[fieldProject].Placeholder = "optional"

	m.refresh()
	return m
}

// reloadTick is how often the TUI checks the tasks file for changes made by
// "gsd add" in another terminal.
type reloadTick struct{}

func pollReload() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return reloadTick{} })
}

func (m *model) Init() tea.Cmd { return pollReload() }

// reloadIfChanged picks up external changes, except while a form or delete
// confirmation is open (they refer to the current tasks; saving merges).
func (m *model) reloadIfChanged() {
	if m.mode == modeForm || m.mode == modeConfirm || !m.store.Changed() {
		return
	}
	selID := 0
	if t := m.selected(); t != nil {
		selID = t.ID
	}
	before := len(m.store.Tasks)
	if err := m.store.Reload(); err != nil {
		m.status = "Reload failed: " + err.Error()
		return
	}
	m.visible = nil // indexes are stale
	m.refresh()
	m.selectID(selID)
	if m.mode == modePicker {
		m.pickItems, m.pickCounts = m.projects()
		m.pickCursor = clamp(m.pickCursor, 0, len(m.pickItems)-1)
	}
	m.ensureVisible()
	if n := len(m.store.Tasks) - before; n > 0 {
		m.status = fmt.Sprintf("%d new task(s) added from the command line", n)
	}
}

// ---------------------------------------------------------------- data ---

func (m *model) selected() *Task {
	if m.cursor < 0 || m.cursor >= len(m.visible) || m.visible[m.cursor] >= len(m.store.Tasks) {
		return nil
	}
	return &m.store.Tasks[m.visible[m.cursor]]
}

func (m *model) selectID(id int) {
	for i, idx := range m.visible {
		if m.store.Tasks[idx].ID == id {
			m.cursor = i
			return
		}
	}
}

// projects returns the sorted distinct projects and how many tasks use each.
// Tasks without a project are counted under "".
func (m *model) projects() ([]string, map[string]int) {
	counts := map[string]int{}
	for _, t := range m.store.Tasks {
		counts[t.Project]++
	}
	values := make([]string, 0, len(counts))
	for v := range counts {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool {
		return strings.ToLower(values[i]) < strings.ToLower(values[j])
	})
	return values, counts
}

// refresh rebuilds the visible list from filters, search and sorting, keeping
// the cursor on the same task when it is still visible.
func (m *model) refresh() {
	selID := 0
	if t := m.selected(); t != nil {
		selID = t.ID
	}

	// Drop filter values that no task uses any more, so a stale filter can
	// never hide everything.
	_, projs := m.projects()
	for v := range m.projFilter {
		if _, ok := projs[v]; !ok {
			delete(m.projFilter, v)
		}
	}

	var idx []int
	for i, t := range m.store.Tasks {
		if len(m.projFilter) > 0 && !m.projFilter[t.Project] {
			continue
		}
		if m.statusFilter == statusOpen && t.Done || m.statusFilter == statusDone && !t.Done {
			continue
		}
		idx = append(idx, i)
	}

	if q := strings.TrimSpace(m.search.Value()); q != "" {
		// Fuzzy search ranks by match quality, which overrides column sorting.
		hay := make([]string, len(idx))
		for k, i := range idx {
			t := m.store.Tasks[i]
			hay[k] = t.Description + " " + t.Project
		}
		matches := fuzzy.Find(q, hay)
		ranked := make([]int, 0, len(matches))
		for _, mt := range matches {
			ranked = append(ranked, idx[mt.Index])
		}
		idx = ranked
	} else {
		sort.SliceStable(idx, func(a, b int) bool {
			if m.sortDesc {
				a, b = b, a
			}
			return m.less(m.store.Tasks[idx[a]], m.store.Tasks[idx[b]])
		})
	}

	// Open important tasks are pinned to the top, keeping their order.
	pinned := make([]int, 0, len(idx))
	rest := make([]int, 0, len(idx))
	for _, i := range idx {
		if t := m.store.Tasks[i]; t.Important && !t.Done {
			pinned = append(pinned, i)
		} else {
			rest = append(rest, i)
		}
	}
	idx = append(pinned, rest...)

	m.visible = idx
	if selID != 0 {
		m.selectID(selID)
	}
	m.clampCursor()
}

func (m *model) less(a, b Task) bool {
	cmp := 0
	switch m.sortCol {
	case sortStatus:
		if a.Done != b.Done {
			return !a.Done
		}
	case sortDescription:
		cmp = strings.Compare(strings.ToLower(a.Description), strings.ToLower(b.Description))
	case sortProject:
		cmp = strings.Compare(strings.ToLower(a.Project), strings.ToLower(b.Project))
	}
	if cmp != 0 {
		return cmp < 0
	}
	return a.ID < b.ID
}

func (m *model) clampCursor() {
	if m.cursor >= len(m.visible) {
		m.cursor = len(m.visible) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *model) move(delta int) {
	m.cursor += delta
	m.clampCursor()
}

func (m *model) persist() {
	if err := m.store.Save(); err != nil {
		m.status = "Save failed: " + err.Error()
	}
}

// -------------------------------------------------------------- update ---

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case reloadTick:
		m.reloadIfChanged()
		return m, pollReload()

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		m.status = ""
		var cmd tea.Cmd
		switch m.mode {
		case modeList:
			cmd = m.updateList(msg)
		case modeSearch:
			cmd = m.updateSearch(msg)
		case modePicker:
			m.updatePicker(msg)
		case modeForm:
			cmd = m.updateForm(msg)
		case modeConfirm:
			m.updateConfirm(msg)
		}
		m.ensureVisible()
		return m, cmd
	}

	// Anything else (cursor blink etc.) goes to the focused text widget.
	var cmd tea.Cmd
	switch m.mode {
	case modeSearch:
		m.search, cmd = m.search.Update(msg)
	case modeForm:
		m.inputs[m.formField], cmd = m.inputs[m.formField].Update(msg)
	}
	return m, cmd
}

// archiveLocked lists the keys that change tasks; they are off in the archive.
var archiveLocked = map[string]bool{" ": true, "n": true, "e": true, "enter": true, "x": true, "i": true, "A": true}

func (m *model) updateList(msg tea.KeyMsg) tea.Cmd {
	page := m.listRows()
	if m.store.ReadOnly() && archiveLocked[msg.String()] {
		m.status = "The archive is read-only"
		return nil
	}
	switch msg.String() {
	case "q":
		return tea.Quit
	case "/":
		m.mode = modeSearch
		return m.search.Focus()
	case "esc":
		if m.search.Value() != "" {
			m.search.SetValue("")
			m.refresh()
		}

	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown", "ctrl+f":
		m.move(page)
	case "pgup", "ctrl+b":
		m.move(-page)
	case "g", "home":
		m.move(-len(m.visible))
	case "G", "end":
		m.move(len(m.visible))

	case "s":
		m.sortCol = (m.sortCol + 1) % sortCount
		m.refresh()
	case "S":
		m.sortDesc = !m.sortDesc
		m.refresh()

	case "a":
		m.projFilter = map[string]bool{}
		m.statusFilter = statusAll
		m.refresh()
	case "p":
		m.openPicker()
	case "o":
		m.toggleStatusFilter(statusOpen)
	case "d":
		m.toggleStatusFilter(statusDone)

	case " ":
		if t := m.selected(); t != nil {
			t.Done = !t.Done
			t.CompletedAt = nil
			if t.Done {
				now := time.Now()
				t.CompletedAt = &now
			}
			m.persist()
			m.refresh()
		}
	case "n":
		return m.openForm(nil)
	case "e", "enter":
		if t := m.selected(); t != nil {
			return m.openForm(t)
		}
	case "x":
		if m.selected() != nil {
			m.confirmArchive = false
			m.mode = modeConfirm
		}
	case "t":
		m.runExport()
	case "i":
		if t := m.selected(); t != nil {
			t.Important = !t.Important
			m.persist()
			m.refresh() // keeps the cursor on the task as it moves
			if t := m.selected(); t != nil && m.status == "" {
				if t.Important {
					m.status = "Marked as important"
				} else {
					m.status = "No longer important"
				}
			}
		}
	case "A":
		if m.store.DoneCount() == 0 {
			m.status = "No completed tasks to archive"
		} else {
			m.confirmArchive = true
			m.mode = modeConfirm
		}
	}
	return nil
}

func (m *model) toggleStatusFilter(f statusFilter) {
	if m.statusFilter == f {
		m.statusFilter = statusAll
	} else {
		m.statusFilter = f
	}
	m.refresh()
}

func (m *model) updateSearch(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		m.search.Blur()
		m.mode = modeList
		return nil
	case "esc":
		m.search.SetValue("")
		m.search.Blur()
		m.mode = modeList
		m.refresh()
		return nil
	case "down":
		m.move(1)
		return nil
	case "up":
		m.move(-1)
		return nil
	}
	before := m.search.Value()
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	if m.search.Value() != before {
		m.refresh()
		m.cursor = 0 // best match first
	}
	return cmd
}

func (m *model) openPicker() {
	m.pickItems, m.pickCounts = m.projects()
	m.pickCursor = 0
	m.mode = modePicker
}

func (m *model) updatePicker(msg tea.KeyMsg) {
	switch msg.String() {
	case "esc", "enter", "q", "p":
		m.mode = modeList
	case "j", "down":
		if m.pickCursor < len(m.pickItems)-1 {
			m.pickCursor++
		}
	case "k", "up":
		if m.pickCursor > 0 {
			m.pickCursor--
		}
	case " ":
		if m.pickCursor < len(m.pickItems) {
			v := m.pickItems[m.pickCursor]
			if m.projFilter[v] {
				delete(m.projFilter, v)
			} else {
				m.projFilter[v] = true
			}
			m.refresh()
		}
	case "a":
		m.projFilter = map[string]bool{}
		m.refresh()
	}
}

func (m *model) updateConfirm(msg tea.KeyMsg) {
	yes := msg.String() == "y" || msg.String() == "Y"
	if yes && m.confirmArchive {
		selID := 0
		if t := m.selected(); t != nil {
			selID = t.ID
		}
		n, err := m.store.Archive()
		m.visible = nil // indexes are stale
		m.refresh()
		m.selectID(selID)
		if err != nil {
			m.status = "Archive failed: " + err.Error()
		} else {
			m.status = fmt.Sprintf("Archived %d completed task(s)", n)
		}
	} else if yes {
		if t := m.selected(); t != nil {
			m.store.Delete(t.ID)
			m.visible = nil // indexes are stale; cursor position is kept
			m.persist()
			m.refresh()
			if m.status == "" {
				m.status = "Task deleted"
			}
		}
	}
	m.mode = modeList
}

// ---------------------------------------------------------------- form ---

func (m *model) openForm(t *Task) tea.Cmd {
	m.editID = 0
	desc, proj := "", ""
	if t != nil {
		m.editID = t.ID
		desc, proj = t.Description, t.Project
	}
	m.inputs[fieldDescription].SetValue(desc)
	m.inputs[fieldProject].SetValue(proj)
	for i := range m.inputs {
		m.inputs[i].CursorEnd()
	}
	m.mode = modeForm
	m.resize()
	return m.focusField(fieldDescription)
}

func (m *model) focusField(field int) tea.Cmd {
	m.formField = (field + fieldCount) % fieldCount
	for i := range m.inputs {
		m.inputs[i].Blur()
	}
	return m.inputs[m.formField].Focus()
}

func (m *model) updateForm(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.mode = modeList
		return nil
	case "ctrl+s":
		m.saveForm()
		return nil
	case "tab", "down":
		return m.focusField(m.formField + 1)
	case "shift+tab", "up":
		return m.focusField(m.formField - 1)
	case "enter":
		// Enter on the last field saves; earlier fields move on.
		if m.formField == fieldCount-1 {
			m.saveForm()
			return nil
		}
		return m.focusField(m.formField + 1)
	}
	var cmd tea.Cmd
	m.inputs[m.formField], cmd = m.inputs[m.formField].Update(msg)
	return cmd
}

func (m *model) saveForm() {
	desc := strings.TrimSpace(m.inputs[fieldDescription].Value())
	if desc == "" {
		m.status = "Description is required"
		_ = m.focusField(fieldDescription)
		return
	}
	t := Task{
		Description: desc,
		Project:     strings.TrimSpace(m.inputs[fieldProject].Value()),
	}
	id := m.editID
	if id == 0 {
		id = m.store.Add(t)
	} else if existing := m.store.Find(id); existing != nil {
		existing.Description, existing.Project = t.Description, t.Project
	}
	m.persist()
	m.mode = modeList
	m.refresh()
	m.selectID(id)
	if m.status == "" {
		m.status = "Task saved"
	}
}
