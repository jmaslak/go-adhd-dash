// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package tasklist keeps each user's own lists of one-time tasks, the
// tasklists, in a JSON file of theirs, readable only by the server's user.
package tasklist

import (
	"cmp"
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
	"unicode/utf8"
)

// Inbox is the tasklist every user starts with.
const Inbox = "Inbox"

// Entry is one task on a tasklist.
type Entry struct {
	List string `json:"category"` // the name of the tasklist it is on

	// ID is unique among its user's tasks and never reused.
	ID int `json:"id"`

	Title string `json:"title"`

	// Notes are its notes, of any number of lines; "" for none.
	Notes string `json:"notes,omitempty"`

	// Due is the day it is due, yyyy-mm-dd; "" for no due date.
	Due string `json:"due,omitempty"`

	// ReturnTo is the name of the tasklist it goes back to at the start of
	// the day ReturnOn, yyyy-mm-dd; both "" for none.
	ReturnTo string `json:"return_to,omitempty"`
	ReturnOn string `json:"return_on,omitempty"`

	// ReturnTrello is the Trello list it goes back to then instead; nil for
	// none. No more than one of it and ReturnTo is set.
	ReturnTrello *TrelloList `json:"return_trello,omitempty"`

	// Card is the ID of the Trello card it was moved from, archived since,
	// which is used again if it is moved to Trello; "" for none.
	Card string `json:"card,omitempty"`

	// CardNotes is set if Notes began as the card's. One moved here before
	// tasks had notes left them on the card.
	CardNotes bool `json:"card_notes,omitempty"`
}

// MaxNotes is the most characters notes may have, which is Trello's limit.
const MaxNotes = 16384

// ErrNotesChanged reports notes not saved because they are no longer what
// they were when their editing began.
var ErrNotesChanged = errors.New("the notes have been changed since")

// TrelloList is a Trello list, by the IDs that find it and the names to
// show.
type TrelloList struct {
	BoardID string `json:"board_id"`
	Board   string `json:"board"`
	ListID  string `json:"list_id"`
	List    string `json:"list"`
}

// List is one tasklist.
type List struct {
	Name string

	// Tag is shown in brackets before the list's tasks; "" for none.
	Tag string

	// Shown is whether its tasks are on the task screen and dashboard.
	Shown bool

	// Temporary is whether tasks moved to it go back at midnight.
	Temporary bool
}

// file is a user's file. Tasklists were once called categories, and still
// are in the file, so that those already written can be read. It keeps the
// lists hidden, not those shown, so that a file written before lists could
// be hidden shows them all.
type file struct {
	Categories []string          `json:"categories"`
	Hidden     []string          `json:"hidden,omitempty"`
	Tags       map[string]string `json:"tags,omitempty"` // by list name
	Temporary  []string          `json:"temporary,omitempty"`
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
		out[i] = List{Name: name, Tag: f.Tags[name], Shown: !slices.Contains(f.Hidden, name), Temporary: slices.Contains(f.Temporary, name)}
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
		var names, hidden, temporary []string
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
			if value.Temporary {
				temporary = append(temporary, name)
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
			if e.ReturnTo == "" {
				continue
			}
			if f.Entries[i].ReturnTo = renamed[e.ReturnTo]; f.Entries[i].ReturnTo == "" {
				return fmt.Errorf("%q goes back to %q at midnight; have it stay before removing that", e.Title, e.ReturnTo)
			}
		}
		f.Hidden, f.Tags, f.Temporary = hidden, tags, temporary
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

// Get returns the entry with ID id, as it is now.
func (s *Store) Get(owner, id int) (Entry, error) {
	f, err := s.read(owner)
	if err != nil {
		return Entry{}, err
	}
	i, err := f.index(id)
	if err != nil {
		return Entry{}, err
	}
	return f.Entries[i], nil
}

// Save adds e at the end of its list if its ID is zero, else changes the
// title and due date of the entry with its ID.
func (s *Store) Save(owner int, e Entry) error {
	_, err := s.Put(owner, e)
	return err
}

// Put does as Save does, returning the entry's ID.
func (s *Store) Put(owner int, e Entry) (int, error) {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		return 0, errors.New("type a title")
	}
	if _, err := time.Parse(time.DateOnly, e.Due); e.Due != "" && err != nil {
		return 0, fmt.Errorf("%q is not a date, yyyy-mm-dd", e.Due)
	}
	err := s.update(owner, func(f *file) error {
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
	return e.ID, err
}

// SetNotes changes the notes of the entry with ID id, if they are still
// was, or whatever they are if was is nil.
func (s *Store) SetNotes(owner, id int, was *string, notes string) error {
	if n := utf8.RuneCountInString(notes); n > MaxNotes {
		return fmt.Errorf("notes can be at most %d characters", MaxNotes)
	}
	return s.update(owner, func(f *file) error {
		i, err := f.index(id)
		if err != nil {
			return err
		}
		if was != nil && f.Entries[i].Notes != *was {
			return ErrNotesChanged
		}
		f.Entries[i].Notes = notes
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
// before, or at the end for zero. Moved to a temporary list from another,
// it goes back at the start of the day until, yyyy-mm-dd, to the list it was
// on, or if it was to go back already, to where that was.
func (s *Store) Move(owner, id int, list string, before int, until string) error {
	return s.update(owner, func(f *file) error {
		if !slices.Contains(f.Temporary, list) {
			until = ""
		}
		return f.move(id, list, before, until)
	})
}

// CancelReturn has the entry with ID id stay on the list it is on.
func (s *Store) CancelReturn(owner, id int) error {
	return s.update(owner, func(f *file) error {
		i, err := f.index(id)
		if err != nil {
			return err
		}
		f.Entries[i].ReturnTo, f.Entries[i].ReturnOn, f.Entries[i].ReturnTrello = "", "", nil
		return nil
	})
}

// ReturnDue moves each of owner's entries due to go back by today,
// yyyy-mm-dd, to the end of the tasklist it goes back to, returning them.
// Those going back to Trello are left for the caller.
func (s *Store) ReturnDue(owner int, today string) ([]Entry, error) {
	due := func(e Entry) bool { return e.ReturnTo != "" && e.ReturnOn <= today }
	// Most often there are none, and nothing to write.
	if _, entries, err := s.Load(owner); err != nil || !slices.ContainsFunc(entries, due) {
		return nil, err
	}
	var moved []Entry
	err := s.update(owner, func(f *file) error {
		for _, e := range slices.Clone(f.Entries) {
			if !due(e) {
				continue
			}
			if err := f.move(e.ID, e.ReturnTo, 0, ""); err != nil {
				return err
			}
			moved = append(moved, f.Entries[len(f.Entries)-1])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// move moves the entry with ID id to list, before the entry there with ID
// before, or at the end for zero. On another list than it was, it goes back
// on the day until, or with until "", nowhere; on the same one, where it
// goes back to is kept.
func (f *file) move(id int, list string, before int, until string) error {
	if !slices.Contains(f.Categories, list) {
		return errors.New("unknown tasklist")
	}
	i, err := f.index(id)
	if err != nil {
		return err
	}
	e := f.Entries[i]
	if list != e.List {
		home, card := cmp.Or(e.ReturnTo, e.List), e.ReturnTrello
		e.ReturnTo, e.ReturnOn, e.ReturnTrello = "", "", nil
		switch {
		case until == "":
		case card != nil:
			e.ReturnTrello, e.ReturnOn = card, until
		case home != list:
			e.ReturnTo, e.ReturnOn = home, until
		}
	}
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
