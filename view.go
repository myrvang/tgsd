package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	// Greyscale theme: white for emphasis and focus, light grey for text,
	// mid grey for borders and secondary text.
	colAccent = lipgloss.Color("#FFFFFF")
	colText   = lipgloss.Color("#D0D0D0")
	colDim    = lipgloss.Color("#767676")
	colBorder = lipgloss.Color("#4E4E4E")
	colBlack  = lipgloss.Color("#000000")
	colDoneFg = lipgloss.Color("#808080")
	colBarOff = lipgloss.Color("#5A5A5A")
	colTick   = lipgloss.Color("#A3E1B5") // the only colour: done ticks
	colTickOn = lipgloss.Color("#2F7A4A") // tick on the white selected row

	styText      = lipgloss.NewStyle().Foreground(colText)
	styImportant = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styDim       = lipgloss.NewStyle().Foreground(colDim)
	styAccent    = lipgloss.NewStyle().Foreground(colAccent)
	styHeader    = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	stySelected  = lipgloss.NewStyle().Foreground(colBlack).Background(colAccent).Bold(true)
	styDone      = lipgloss.NewStyle().Foreground(colDoneFg)
	styTick      = lipgloss.NewStyle().Foreground(colTick)
	styTickSel   = stySelected.Foreground(colTickOn)
	styBarOn     = lipgloss.NewStyle().Foreground(colAccent)
	styBarOff    = lipgloss.NewStyle().Foreground(colBarOff)
)

const (
	headerH   = 4 // completion line, blank, progress line, blank
	topH      = 3 // search / filters row
	footerH   = 6 // message line, 4 help lines, blank
	minWidth  = 70
	minHeight = 22
	barWidth  = 32 // progress bar cells
	noneLabel = "(none)"
)

// dims returns the widths of the search and filter boxes and the height of
// the task list.
func (m *model) dims() (searchW, filterW, mainH int) {
	filterW = clamp(m.width*28/100, 26, 46)
	searchW = m.width - filterW - 1
	mainH = m.height - headerH - topH - footerH
	return
}

// listRows is how many task rows fit in the table.
func (m *model) listRows() int {
	_, _, mainH := m.dims()
	rows := mainH - 4 // borders + header + separator
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *model) ensureVisible() {
	rows := m.listRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	if max := len(m.visible) - rows; m.offset > max {
		m.offset = max
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

// resize pushes the current terminal size into the text widgets.
func (m *model) resize() {
	searchW, _, _ := m.dims()
	m.search.Width = clamp(searchW-7, 5, 500)
	for i := range m.inputs {
		m.inputs[i].Width = clamp(m.formWidth()-8, 5, 500)
	}
	m.ensureVisible()
}

// formWidth is the width of the new/edit task modal.
func (m *model) formWidth() int {
	return clamp(m.width*55/100, 60, 84)
}

// ---------------------------------------------------------------- view ---

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.width < minWidth || m.height < minHeight {
		return fmt.Sprintf("Terminal too small (%dx%d). Need at least %dx%d.", m.width, m.height, minWidth, minHeight)
	}
	searchW, filterW, mainH := m.dims()

	searchCol, listCol := colBorder, colBorder
	switch m.mode {
	case modeSearch:
		searchCol = colAccent
	case modeList, modeConfirm:
		listCol = colAccent
	}

	top := lipgloss.JoinHorizontal(lipgloss.Top,
		box("", " "+m.search.View(), searchW, topH, searchCol),
		" ",
		box("Filters", " "+m.filterSummary(filterW-3), filterW, topH, colBorder),
	)
	// The project column starts where the filter box's text does.
	list := box("", m.tableView(m.width-2, mainH-2, searchW-6), m.width, mainH, listCol)

	footer := []string{" " + m.statsLine()}
	footer = append(footer, m.helpLines()...)
	footer = append(footer, "")
	for i, l := range footer {
		footer[i] = ansi.Truncate(l, m.width, "…")
	}

	screen := m.headerView() + "\n" + top + "\n" + list + "\n" + strings.Join(footer, "\n")
	switch m.mode {
	case modeForm:
		screen = m.overlay(screen, m.formModal())
	case modePicker:
		screen = m.overlay(screen, m.pickerModal())
	}
	return screen
}

// completion returns the done and total task counts and the percentage done,
// rounded, but never 100 until every task is done.
func (m *model) completion() (done, total, pct int) {
	total = len(m.store.Tasks)
	done = m.store.DoneCount()
	if total == 0 {
		return 0, 0, 0
	}
	pct = (done*100 + total/2) / total
	if pct == 100 && done < total {
		pct = 99
	}
	return done, total, pct
}

// headerView draws the completion summary and progress bar above the search.
func (m *model) headerView() string {
	done, total, pct := m.completion()

	filled := 0
	if total > 0 {
		filled = (done*barWidth + total/2) / total
		if filled == barWidth && done < total {
			filled = barWidth - 1
		}
		if filled == 0 && done > 0 {
			filled = 1
		}
	}
	bar := styBarOn.Render(strings.Repeat("█", filled)) +
		styBarOff.Render(strings.Repeat("░", barWidth-filled))

	title := fmt.Sprintf("%d%% Complete (%d/%d)", pct, done, total)
	if m.store.ReadOnly() {
		title = fmt.Sprintf("Archive: %d completed tasks (read-only)", total)
	}
	lines := []string{
		" " + styHeader.Render(title),
		"",
		" " + styText.Render("Progress: ") + bar + " " +
			styText.Render(fmt.Sprintf("%d%%", pct)) +
			styDim.Render("    |    ") +
			styText.Render(fmt.Sprintf("Showing %d of %d tasks", len(m.visible), total)) +
			styDim.Render("    |    ") +
			styText.Render(fmt.Sprintf("%d open tasks", total-done)),
		"",
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

// formModal draws the new/edit task form.
func (m *model) formModal() string {
	title := " Edit task "
	if m.editID == 0 {
		title = " New task "
	}
	label := func(field int, name string) string {
		if m.formField == field {
			return " " + styHeader.Render(name)
		}
		return " " + styText.Render(name)
	}
	existing := ""
	if values, _ := m.projects(); len(values) > 0 {
		var named []string
		for _, v := range values {
			if v != "" {
				named = append(named, v)
			}
		}
		if len(named) > 0 {
			existing = styDim.Render("   existing: " + strings.Join(named, ", "))
		}
	}
	hint := styAccent.Render("tab") + styDim.Render(" next field  ") +
		styAccent.Render("enter") + styDim.Render(" next / save  ") +
		styAccent.Render("esc") + styDim.Render(" cancel")

	lines := []string{
		"",
		label(fieldDescription, "Description"),
		" " + m.inputs[fieldDescription].View(),
		"",
		label(fieldProject, "Project"),
		" " + m.inputs[fieldProject].View(),
		existing,
		"",
		" " + hint,
	}
	return box(title, strings.Join(lines, "\n"), m.formWidth(), len(lines)+2, colAccent)
}

// pickerModal draws the project filter checklist.
func (m *model) pickerModal() string {
	lines := []string{"", styDim.Render(" Show tasks in any checked project."), ""}
	w := 40
	for i, v := range m.pickItems {
		name := v
		if name == "" {
			name = noneLabel
		}
		check := "[ ]"
		if m.projFilter[v] {
			check = "[✓]"
		}
		text := fmt.Sprintf(" %s %s (%d) ", check, name, m.pickCounts[v])
		if lw := lipgloss.Width(text) + 4; lw > w {
			w = lw
		}
		if i == m.pickCursor {
			text = stySelected.Render(text)
		} else {
			text = styText.Render(text)
		}
		lines = append(lines, " "+text)
	}
	lines = append(lines, "",
		" "+styAccent.Render("space")+styDim.Render(" toggle  ")+
			styAccent.Render("a")+styDim.Render(" clear  ")+
			styAccent.Render("enter")+styDim.Render(" close"))

	// Keep the cursor visible when there are more projects than fit.
	maxBody := m.height - 4
	if len(lines) > maxBody {
		head, items := lines[:3], lines[3:len(lines)-2]
		tail := lines[len(lines)-2:]
		room := maxBody - len(head) - len(tail)
		start := clamp(m.pickCursor-room/2, 0, len(items)-room)
		lines = append(append(append([]string{}, head...), items[start:start+room]...), tail...)
	}
	return box(" Filter: projects ", strings.Join(lines, "\n"), clamp(w, 40, m.width-4), len(lines)+2, colAccent)
}

// overlay dims the screen and draws modal centered on top of it.
func (m *model) overlay(screen, modal string) string {
	rows := strings.Split(modal, "\n")
	w := lipgloss.Width(rows[0])
	h := len(rows)

	bg := strings.Split(screen, "\n")
	for i, l := range bg {
		bg[i] = styDim.Render(ansi.Strip(l))
	}
	x := (m.width - w) / 2
	y := (m.height - h) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	for i, line := range rows {
		row := y + i
		if row >= len(bg) {
			break
		}
		base := bg[row]
		left := ansi.Truncate(base, x, "")
		left += strings.Repeat(" ", x-lipgloss.Width(left))
		right := ansi.TruncateLeft(base, x+w, "")
		bg[row] = left + line + right
	}
	return strings.Join(bg, "\n")
}

// filterSummary describes the active filters in at most w cells, falling
// back to a project count when the project names do not fit.
func (m *model) filterSummary(w int) string {
	status := ""
	switch m.statusFilter {
	case statusOpen:
		status = styAccent.Render("Status: ") + styText.Render("open")
	case statusDone:
		status = styAccent.Render("Status: ") + styText.Render("done")
	}
	join := func(proj string) string {
		switch {
		case proj == "" && status == "":
			return styText.Render("None")
		case proj == "":
			return status
		case status == "":
			return proj
		}
		return proj + styDim.Render(" │ ") + status
	}
	if len(m.projFilter) == 0 {
		return join("")
	}
	label := "Project: "
	if len(m.projFilter) > 1 {
		label = "Projects: "
	}
	full := join(styAccent.Render(label) + styText.Render(joinSet(m.projFilter)))
	if lipgloss.Width(full) <= w {
		return full
	}
	return join(styAccent.Render(label) + styText.Render(fmt.Sprintf("%d selected", len(m.projFilter))))
}

// tableView draws the task table w cells wide; descW is the description
// column's width, and the project column takes the rest.
func (m *model) tableView(w, h, descW int) string {
	projW := w - 9 - descW // 1+3+2 before, 2 between, 1 after

	label := func(col sortColumn, name string) string {
		if m.sortCol != col || strings.TrimSpace(m.search.Value()) != "" {
			return name
		}
		if m.sortDesc {
			return "↓ " + name
		}
		return "↑ " + name
	}
	row := func(check, desc, proj string) string {
		return " " + fit(check, 3) + "  " + fit(desc, descW) + "  " + fit(proj, projW) + " "
	}

	lines := []string{
		styHeader.Render(row(strings.TrimSpace(label(sortStatus, "")), label(sortDescription, "Description"), label(sortProject, "Project"))),
		styDim.Render(" " + strings.Repeat("─", w-2)),
	}

	if len(m.visible) == 0 {
		msg := "No tasks match the current search and filters."
		if len(m.store.Tasks) == 0 {
			msg = "No tasks yet — press n to create one."
		}
		return strings.Join(append(lines, "", styDim.Render(" "+msg)), "\n")
	}

	end := m.offset + h - 2
	if end > len(m.visible) {
		end = len(m.visible)
	}
	for i := m.offset; i < end; i++ {
		t := m.store.Tasks[m.visible[i]]
		style := styText
		switch {
		case i == m.cursor:
			style = stySelected
		case t.Done:
			style = styDone
		case t.Important:
			style = styImportant
		}
		text := style.Render(row("[ ]", t.Description, t.Project))
		if t.Done {
			// Colour only the tick: " [" + ✓ + "]" + rest of the row.
			tick := styTick
			if i == m.cursor {
				tick = styTickSel
			}
			rest := row("[ ]", t.Description, t.Project)[len(" [ ]"):]
			text = style.Render(" [") + tick.Render("✓") + style.Render("]"+rest)
		}
		lines = append(lines, text)
	}
	return strings.Join(lines, "\n")
}

func (m *model) statsLine() string {
	if m.mode == modeConfirm && m.confirmArchive {
		target := m.store.donePath
		if target == "" {
			target = "the archive (demo mode, not saved)"
		}
		return styAccent.Render(fmt.Sprintf("Archive %d completed task(s) to %s? Press y to confirm, any other key to cancel.", m.store.DoneCount(), target))
	}
	if m.mode == modeConfirm {
		if t := m.selected(); t != nil {
			return styAccent.Render(fmt.Sprintf("Delete %q? Press y to confirm, any other key to cancel.", t.Description))
		}
	}
	if m.status != "" {
		return styAccent.Render(m.status)
	}
	// Counts now live in the progress header; this line only shows
	// confirmations and one-shot messages.
	return ""
}

func (m *model) helpLines() []string {
	switch m.mode {
	case modeForm:
		return []string{
			helpLine("Form", "tab/↓", "next field", "shift+tab/↑", "previous field", "enter", "next field / save"),
			helpLine("Commands", "ctrl+s", "save", "esc", "cancel"),
			"", "",
		}
	case modePicker:
		return []string{
			helpLine("Navigation", "j/↓", "cursor down", "k/↑", "cursor up"),
			helpLine("Filter", "space", "toggle", "a", "clear", "enter/esc", "close"),
			"", "",
		}
	}
	return []string{
		helpLine("General", "q", "quit", "/", "search", "esc", "clear search", "enter", "exit search", "s/S", "sort column/direction"),
		helpLine("Navigation", "j/↓", "cursor down", "k/↑", "cursor up", "PageUp", "prev page", "PageDown", "next page", "g", "go to top", "G", "go to bottom"),
		helpLine("Filter", "a", "all (no filter)", "p", "projects", "o", "open only", "d", "done only"),
		m.commandsHelp(),
	}
}

func (m *model) commandsHelp() string {
	if m.store.ReadOnly() {
		return helpLine("Commands", "t", "export")
	}
	return helpLine("Commands", "space", "toggle done", "n", "new", "e", "edit", "i", "important", "x", "delete", "A", "archive done", "t", "export")
}

// ------------------------------------------------------------- helpers ---

// helpLine renders "Label     : key: text key: text ..." from key/text pairs.
func helpLine(label string, pairs ...string) string {
	var b strings.Builder
	b.WriteString(" " + styText.Render(fmt.Sprintf("%-10s: ", label)))
	for i := 0; i+1 < len(pairs); i += 2 {
		b.WriteString(styAccent.Render(pairs[i]) + styText.Render(": "+pairs[i+1]+" "))
	}
	return b.String()
}

// box draws a rounded border of exactly w x h cells around body, with an
// optional title set into the top edge. Body lines are truncated and padded.
func box(title, body string, w, h int, color lipgloss.Color) string {
	innerW, innerH := w-2, h-2
	border := lipgloss.NewStyle().Foreground(color)

	title = ansi.Truncate(title, innerW, "")
	top := border.Render("╭") + styText.Render(title) +
		border.Render(strings.Repeat("─", innerW-lipgloss.Width(title))+"╮")

	lines := strings.Split(body, "\n")
	out := make([]string, 0, h)
	out = append(out, top)
	for i := 0; i < innerH; i++ {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(lines[i], innerW, "…")
		}
		pad := innerW - lipgloss.Width(line)
		out = append(out, border.Render("│")+line+strings.Repeat(" ", pad)+border.Render("│"))
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", innerW)+"╯"))
	return strings.Join(out, "\n")
}

// fit truncates or pads a single-line string to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	s = ansi.Truncate(s, w, "…")
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

func joinSet(set map[string]bool) string {
	values := make([]string, 0, len(set))
	for v := range set {
		if v == "" {
			v = noneLabel
		}
		values = append(values, v)
	}
	sort.Strings(values)
	return strings.Join(values, ", ")
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
