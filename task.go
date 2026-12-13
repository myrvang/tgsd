package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Task is a single to-do item. Older files may also hold "category" and
// "note" fields; they are ignored when read.
type Task struct {
	ID          int        `json:"id"`
	Description string     `json:"description"`
	Project     string     `json:"project"`
	Done        bool       `json:"done"`
	Important   bool       `json:"important,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// Store holds all tasks and persists them as JSON. An empty path means
// in-memory only (demo mode).
type Store struct {
	path     string
	donePath string // archive file for completed tasks
	archive  bool   // path is the done file, opened read-only to review it

	// Change tracking, so tasks added from the command line while the TUI is
	// open are picked up rather than overwritten.
	modTime  time.Time // tasks file mtime when last read or written
	loadedID int       // NextID when last read from disk
	NextID   int       `json:"next_id"`
	Tasks    []Task    `json:"tasks"`
}

func LoadStore(path, donePath string) (*Store, error) {
	s := &Store{path: path, donePath: donePath, NextID: 1}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	s.fixNextID()
	s.loadedID = s.NextID
	s.modTime = fileModTime(path)
	return s, nil
}

func (s *Store) fixNextID() {
	for _, t := range s.Tasks {
		if t.ID >= s.NextID {
			s.NextID = t.ID + 1
		}
	}
}

func fileModTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// LoadArchive opens the done file as a read-only store, so archived tasks
// can be reviewed with the same list. Saving it never writes anything.
func LoadArchive(path string) (*Store, error) {
	s := &Store{path: path, archive: true, NextID: 1}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var file archiveFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, raw := range file.Tasks {
		var t Task
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		s.Tasks = append(s.Tasks, t)
	}
	s.fixNextID()
	s.modTime = fileModTime(path)
	return s, nil
}

// ReadOnly reports whether this store shows the archive.
func (s *Store) ReadOnly() bool { return s.archive }

// Changed reports whether another process wrote the tasks file since this
// store last read or wrote it.
func (s *Store) Changed() bool {
	return s.path != "" && !fileModTime(s.path).Equal(s.modTime)
}

// Reload replaces the in-memory tasks with the file's contents.
func (s *Store) Reload() error {
	load := func() (*Store, error) { return LoadStore(s.path, s.donePath) }
	if s.archive {
		load = func() (*Store, error) { return LoadArchive(s.path) }
	}
	fresh, err := load()
	if err != nil {
		return err
	}
	s.NextID, s.Tasks, s.modTime, s.loadedID = fresh.NextID, fresh.Tasks, fresh.modTime, fresh.loadedID
	return nil
}

// mergeExternal folds in tasks another process (gsd add) created after this
// store last loaded, so saving does not wipe them. Tasks it knew about are
// left as they are in memory, so local edits and deletions win.
func (s *Store) mergeExternal() error {
	disk, err := LoadStore(s.path, s.donePath)
	if err != nil {
		return err
	}
	have := map[int]bool{}
	for _, t := range s.Tasks {
		have[t.ID] = true
	}
	for _, t := range disk.Tasks {
		if t.ID < s.loadedID {
			continue // existed when we loaded: our copy (or its deletion) wins
		}
		if have[t.ID] {
			t.ID = s.NextID // both sides created a task with this ID
		}
		s.Tasks = append(s.Tasks, t)
		have[t.ID] = true
		s.fixNextID()
	}
	return nil
}

// Save writes atomically: temp file in the same directory, then rename.
func (s *Store) Save() error {
	if s.path == "" || s.archive {
		return nil
	}
	if s.Changed() {
		if err := s.mergeExternal(); err != nil {
			return err
		}
	}
	if err := writeJSON(s.path, s); err != nil {
		return err
	}
	s.modTime = fileModTime(s.path)
	s.loadedID = s.NextID
	return nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// archiveFile is the on-disk shape of the done file.
// Entries are kept as raw JSON so tasks archived by older versions keep every
// field they were written with.
type archiveFile struct {
	Tasks []json.RawMessage `json:"tasks"`
}

func (s *Store) DoneCount() int {
	n := 0
	for _, t := range s.Tasks {
		if t.Done {
			n++
		}
	}
	return n
}

// Archive moves all completed tasks to the done file, appending to what is
// already there. The done file is written first, so a failure can leave a
// task in both files but never in neither.
func (s *Store) Archive() (int, error) {
	var done, open []Task
	for _, t := range s.Tasks {
		if t.Done {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	if len(done) == 0 || s.archive {
		return 0, nil
	}
	if s.donePath != "" {
		var archive archiveFile
		data, err := os.ReadFile(s.donePath)
		if err == nil {
			if err := json.Unmarshal(data, &archive); err != nil {
				return 0, fmt.Errorf("%s: %w", s.donePath, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		for _, t := range done {
			raw, err := json.Marshal(t)
			if err != nil {
				return 0, err
			}
			archive.Tasks = append(archive.Tasks, raw)
		}
		if err := writeJSON(s.donePath, archive); err != nil {
			return 0, err
		}
	}
	s.Tasks = open
	return len(done), s.Save()
}

func (s *Store) Add(t Task) int {
	t.ID = s.NextID
	s.NextID++
	t.CreatedAt = time.Now()
	s.Tasks = append(s.Tasks, t)
	return t.ID
}

func (s *Store) Find(id int) *Task {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			return &s.Tasks[i]
		}
	}
	return nil
}

func (s *Store) Delete(id int) {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			s.Tasks = append(s.Tasks[:i], s.Tasks[i+1:]...)
			return
		}
	}
}

func demoStore() *Store {
	s := &Store{NextID: 1}
	samples := []Task{
		{Description: "Write Q4 project status report", Project: "Harbour Office"},
		{Description: "Review section drawings A-301 to A-305", Project: "Harbour Office"},
		{Description: "Send neighbour notification", Project: "Cabin Extension"},
		{Description: "Prepare dispensation request", Project: "Cabin Extension"},
		{Description: "Book dentist appointment", Project: ""},
		{Description: "Renew car insurance", Project: "Admin"},
		{Description: "Buy winter tyres", Project: "Admin"},
		{Description: "Plan weekend ski trip", Project: "Trips"},
		{Description: "Read chapter 4 of the Go book", Project: "Go"},
		{Description: "Build a TUI with Bubble Tea", Project: "Go"},
		{Description: "Back up laptop", Project: ""},
		{Description: "Clean the garage", Project: "House"},
	}
	now := time.Now()
	for i, t := range samples {
		id := s.Add(t)
		task := s.Find(id)
		task.CreatedAt = now.Add(-time.Duration(len(samples)-i) * 26 * time.Hour)
		if i == 1 || i == 6 || i == 10 {
			done := task.CreatedAt.Add(5 * time.Hour)
			task.Done = true
			task.CompletedAt = &done
		}
	}
	return s
}
