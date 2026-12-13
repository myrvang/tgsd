package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// exportMarkdown renders tasks (in the order shown) as a Markdown task list.
// filters describes what the list was narrowed by, or is empty.
func exportMarkdown(title string, tasks []Task, total int, filters string, at time.Time) string {
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	fmt.Fprintf(&b, "Exported %s — %d of %d tasks", at.Format("2006-01-02 15:04"), len(tasks), total)
	if filters != "" {
		b.WriteString(" — " + filters)
	}
	b.WriteString("\n\n")

	if len(tasks) == 0 {
		b.WriteString("_No tasks._\n")
		return b.String()
	}
	for _, t := range tasks {
		check := " "
		if t.Done {
			check = "x"
		}
		desc := escapeMarkdown(t.Description)
		if t.Important && !t.Done {
			desc = "**" + desc + "**"
		}
		fmt.Fprintf(&b, "- [%s] %s", check, desc)
		if t.Project != "" {
			b.WriteString(" — _" + escapeMarkdown(t.Project) + "_")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// escapeMarkdown backslash-escapes characters that would otherwise change
// how a task's text is formatted.
func escapeMarkdown(s string) string {
	return strings.NewReplacer(
		`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`",
		"[", `\[`, "]", `\]`, "<", `\<`, "#", `\#`,
	).Replace(s)
}

// exportFilters describes the active search and filters in plain words.
func (m *model) exportFilters() string {
	var parts []string
	if q := strings.TrimSpace(m.search.Value()); q != "" {
		parts = append(parts, fmt.Sprintf("search %q", q))
	}
	if len(m.projFilter) > 0 {
		parts = append(parts, "project: "+joinSet(m.projFilter))
	}
	switch m.statusFilter {
	case statusOpen:
		parts = append(parts, "open only")
	case statusDone:
		parts = append(parts, "done only")
	}
	return strings.Join(parts, "; ")
}

// runExport writes the shown list to a new file in the export folder.
func (m *model) runExport() {
	if m.exportDir == "" {
		m.status = "Export is not available in demo mode"
		return
	}
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	tasks := make([]Task, 0, len(m.visible))
	for _, i := range m.visible {
		tasks = append(tasks, m.store.Tasks[i])
	}
	title, prefix := "Tasks", "tasks-"
	if m.store.ReadOnly() {
		title, prefix = "Archived tasks", "archive-"
	}
	md := exportMarkdown(title, tasks, len(m.store.Tasks), m.exportFilters(), now)

	if err := os.MkdirAll(m.exportDir, 0o755); err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	name := prefix + now.Format("2006-01-02-150405") + ".md"
	path := filepath.Join(m.exportDir, name)
	// O_EXCL: never overwrite an earlier export.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	_, werr := f.WriteString(md)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		m.status = "Export failed: " + werr.Error()
		return
	}
	m.status = fmt.Sprintf("Exported %d task(s) to %s", len(tasks), shortenHome(path))
}

// shortenHome shows paths under the home directory with "~".
func shortenHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}
