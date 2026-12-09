package main

import (
	"errors"
	"fmt"
	"strings"
)

const addUsage = `usage: gsd add <description> [+project] [!]

  gsd add Buy milk +Groceries
  gsd add Renew passport !                       (important)
  gsd add "Fix the gate +House !"                (whole line quoted)
  gsd add Review drawings "+Harbour Office"      (quote a project with spaces)

+ sets the project and a ! on its own marks the task as important.
Both can appear anywhere. Existing projects are matched without regard
to case. A ! inside a word, as in "Done!", is ordinary text.`

// parseAdd turns the words after "gsd add" into a task. A shell argument
// that starts with + is the project in full, so "+Harbour Office" (quoted)
// keeps its space. Other arguments are split on whitespace and a word
// starting with + inside them is the project too, so the whole line can be
// passed as one quoted string. A lone "+" is ordinary text; a lone "!"
// marks the task as important. (Only a lone "!" is used: in zsh and bash a
// "!" glued to a word, like "!urgent", triggers history expansion.)
func parseAdd(args []string) (Task, error) {
	var t Task
	var words []string

	project := func(word string) bool {
		if len(word) < 2 || word[0] != '+' {
			return false
		}
		value := strings.TrimSpace(word[1:])
		if value == "" {
			return false
		}
		t.Project = value
		return true
	}

	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if project(arg) {
			continue
		}
		for _, w := range strings.Fields(arg) {
			if w == "!" {
				t.Important = true
				continue
			}
			if !project(w) {
				words = append(words, w)
			}
		}
	}

	t.Description = strings.Join(words, " ")
	if t.Description == "" {
		return t, errors.New("a task needs a description")
	}
	return t, nil
}

// matchExisting returns the spelling already in use for value, ignoring
// case, so "+harbour office" lands in the existing "Harbour Office".
func matchExisting(value string, existing []string) string {
	for _, e := range existing {
		if strings.EqualFold(e, value) {
			return e
		}
	}
	return value
}

// runAdd adds one task to the store and saves it.
func runAdd(store *Store, args []string) (string, error) {
	t, err := parseAdd(args)
	if err != nil {
		return "", err
	}
	var projs []string
	for _, x := range store.Tasks {
		projs = append(projs, x.Project)
	}
	t.Project = matchExisting(t.Project, projs)

	id := store.Add(t)
	if err := store.Save(); err != nil {
		return "", err
	}

	msg := fmt.Sprintf("Added task %d: %s", id, t.Description)
	if t.Project != "" {
		msg += "  +" + t.Project
	}
	if t.Important {
		msg += "  (important)"
	}
	return msg, nil
}
