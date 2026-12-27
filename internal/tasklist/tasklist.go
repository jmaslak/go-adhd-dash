// Copyright (C) 2026 Joelle Maslak
// All Rights Reserved - See License

// Package tasklist keeps each user's own lists of one-time tasks, the
// tasklists, in a JSON file of theirs, readable only by the server's user.
package tasklist

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Inbox is the tasklist every user starts with.
const Inbox = "Inbox"

// Entry is one task on a tasklist.
type Entry struct {
	List string `json:"category"` // the name of the tasklist it is on

	// ID is unique among its user's tasks and never reused.
	ID int `json:"id"`

	Title string `json:"title"`

	// Due is the day it is due, yyyy-mm-dd; "" for no due date.
	Due string `json:"due,omitempty"`
}

// List is one tasklist.
type List struct {
	Name string

	// Tag is shown in brackets before the list's tasks; "" for none.
	Tag string

	// Shown is whether its tasks are on the task screen and dashboard.
	Shown bool
}

// file is a user's file. Tasklists were once called categories, and still
// are in the file, so that those already written can be read. It keeps the
// lists hidden, not those shown, so that a file written before lists could
// be hidden shows them all.
type file struct {
	Categories []string          `json:"categories"`
	Hidden     []string          `json:"hidden,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"` // by list name
	LastID     int               `json:"last_id"`
	Entries    []Entry           `json:"entries"`
}

// Store reads and writes the tasklists, a file for each user in Dir. One
// Store is shared by every session.
type Store struct {
	Dir string
	mu  sync.Mutex
}

// fileSuffix ends the name of each user's file, after their ID.
const fileSuffix = ".json"

// path is where owner's file is.
func (s *Store) path(owner int) string {
	return filepath.Join(s.Dir, strconv.Itoa(owner)+fileSuffix)
}

// FileOwner is the ID of the user whose file is called name; ok is false
// if it is no user's file, as one being written is not.
func FileOwner(name string) (owner int, ok bool) {
	id, found := strings.CutSuffix(name, fileSuffix)
	owner, err := strconv.Atoi(id)
	// Only as path writes it: not 03.json, nor +3.json.
	return owner, found && err == nil && owner > 0 && strconv.Itoa(owner) == id
}

// Files are the names of the users' files in dir; none if there is no dir.
func Files(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("reading tasklists: %w", err)
	}
	var names []string
	for _, e := range entries {
		if _, ok := FileOwner(e.Name()); ok {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// Check reports whether the file at path can be read as a user's.
func Check(path string) error {
	_, err := readFile(path)
	return err
}

// read is owner's file; for one who has none yet, that of a new user.
func (s *Store) read(owner int) (file, error) {
	if owner <= 0 {
		return file{}, errors.New("missing user")
	}
	f, err := readFile(s.path(owner))
	if errors.Is(err, os.ErrNotExist) {
		return file{Categories: []string{Inbox}}, nil
	}
	return f, err
}

// readFile is the user's file at path.
func readFile(path string) (file, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return file{}, fmt.Errorf("reading tasklists: %w", err)
	}
	var f file
	if err = json.Unmarshal(data, &f); err != nil {
		return file{}, fmt.Errorf("reading tasklists: %w", err)
	}
	if len(f.Categories) == 0 {
		f.Categories = append([]string{Inbox}, f.Categories...)
	}
	for i := range f.Entries {
		e := &f.Entries[i]
		if e.List == "" {
			e.List = f.Categories[0]
		}
		if !slices.Contains(f.Categories, e.List) {
			f.Categories = append(f.Categories, e.List)
		}
	}
	return f, nil
}

// lists are the user's tasklists, in the order they are kept.
func (f file) lists() []List {
	out := make([]List, len(f.Categories))
	for i, name := range f.Categories {
		out[i] = List{Name: name, Tag: f.Tags[name], Shown: !slices.Contains(f.Hidden, name)}
	}
	return out
}

// Lists returns owner's tasklists.
func (s *Store) Lists(owner int) ([]List, error) {
	lists, _, err := s.Load(owner)
	return lists, err
}

// Load returns owner's tasklists, and the tasks on all of them, in order.
func (s *Store) Load(owner int) ([]List, []Entry, error) {
	f, err := s.read(owner)
	return f.lists(), f.Entries, err
}

// SetLists matches edited rows to the names originally displayed. Renames
// travel with their tasks, even when two rows swap names.
func (s *Store) SetLists(owner int, original, edited []List) error {
	return s.update(owner, func(f *file) error {
		if !slices.Equal(original, f.lists()) {
			return errors.New("tasklists changed in another session, reopen this page")
		}
		var names, hidden []string
		tags := make(map[string]string)
		renamed := make(map[string]string)
		for i, value := range edited {
			name := strings.TrimSpace(value.Name)
			if name == "" {
				continue
			}
			if slices.ContainsFunc(names, func(other string) bool { return strings.EqualFold(name, other) }) {
				return fmt.Errorf("duplicate tasklist %q", name)
			}
			tag := strings.TrimSpace(value.Tag)
			if strings.ContainsAny(tag, ",[] ") {
				return fmt.Errorf("a tag cannot have a space, comma or bracket in it: %q", tag)
			}
			if tag != "" {
				tags[name] = tag
			}
			names = append(names, name)
			if !value.Shown {
				hidden = append(hidden, name)
			}
			if i < len(original) {
				renamed[original[i].Name] = name
			}
		}
		if len(names) == 0 {
			return errors.New("keep at least one tasklist")
		}
		for i, e := range f.Entries {
			name := renamed[e.List]
			if name == "" {
				return fmt.Errorf("move the tasks in %q before removing it", e.List)
			}
			f.Entries[i].List = name
		}
		f.Hidden, f.Tags = hidden, tags
		f.Categories = names
		return nil
	})
}

// index is where in f's entries the one with ID id is.
func (f *file) index(id int) (int, error) {
	i := slices.IndexFunc(f.Entries, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return -1, errors.New("entry no longer exists")
	}
	return i, nil
}

// Save adds e at the end of its list if its ID is zero, else changes the
// title and due date of the entry with its ID.
func (s *Store) Save(owner int, e Entry) error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		return errors.New("type a title")
	}
	if _, err := time.Parse(time.DateOnly, e.Due); e.Due != "" && err != nil {
		return fmt.Errorf("%q is not a date, yyyy-mm-dd", e.Due)
	}
	return s.update(owner, func(f *file) error {
		if e.ID != 0 {
			i, err := f.index(e.ID)
			if err != nil {
				return err
			}
			f.Entries[i].Title, f.Entries[i].Due = e.Title, e.Due
			return nil
		}
		e.List = strings.TrimSpace(e.List)
		if e.List == "" {
			e.List = f.Categories[0]
		}
		if !slices.Contains(f.Categories, e.List) {
			return errors.New("tasklist changed, reopen Add Task")
		}
		f.LastID++
		e.ID = f.LastID
		f.Entries = append(f.Entries, e)
		return nil
	})
}

// Delete removes the entry with ID id.
func (s *Store) Delete(owner, id int) error {
	return s.update(owner, func(f *file) error {
		i, err := f.index(id)
		if err != nil {
			return err
		}
		f.Entries = slices.Delete(f.Entries, i, i+1)
		return nil
	})
}

// Move moves the entry with ID id to list, before the entry there with ID
// before, or at the end for zero.
func (s *Store) Move(owner, id int, list string, before int) error {
	return s.update(owner, func(f *file) error {
		if !slices.Contains(f.Categories, list) {
			return errors.New("unknown tasklist")
		}
		i, err := f.index(id)
		if err != nil {
			return err
		}
		e := f.Entries[i]
		e.List = list
		f.Entries = slices.Delete(f.Entries, i, i+1)
		at := len(f.Entries)
		if before != 0 {
			at, err = f.index(before)
			if err != nil || f.Entries[at].List != list {
				return errors.New("task list changed")
			}
		}
		f.Entries = slices.Insert(f.Entries, at, e)
		return nil
	})
}

// RemoveOwned removes the file of every user gone says is gone, reporting
// how many tasks there were on their tasklists. A file that cannot be read
// is removed too, its tasks not counted.
func (s *Store) RemoveOwned(gone func(owner int) bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := Files(s.Dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, name := range names {
		owner, _ := FileOwner(name)
		if !gone(owner) {
			continue
		}
		f, _ := s.read(owner) // only to count its tasks
		if err := os.Remove(s.path(owner)); err != nil {
			return n, fmt.Errorf("removing tasklists: %w", err)
		}
		n += len(f.Entries)
	}
	return n, nil
}

// update changes owner's file with change, writing nothing if it fails.
func (s *Store) update(owner int, change func(*file) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.read(owner)
	if err != nil {
		return err
	}
	if err := change(&f); err != nil {
		return err
	}
	if err := s.write(owner, f); err != nil {
		return fmt.Errorf("writing tasklists: %w", err)
	}
	return nil
}

// write replaces owner's file by renaming a new one over it, so that a
// reader never sees it half written and a failure leaves the old one.
func (s *Store) write(owner int, f file) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // gone after the rename
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := errors.Join(enc.Encode(f), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path(owner))
}
