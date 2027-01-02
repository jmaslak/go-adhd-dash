// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// tasklistPrefix starts a tasklist's task's ID, its entry's ID after it.
const tasklistPrefix = "tasklist:"

// tasklistDashTag is where a task's tags go, in the dashboard's task list,
// for why the tasklists could not be read.
const tasklistDashTag = "[tasklist]"

// withEntries is the tasks on those of owner's tasklists that are shown.
func withEntries(s *tasklist.Store, owner int, loc *time.Location) ([]tasks.Task, error) {
	lists, entries, err := s.Load(owner)
	return entryTasks(slices.DeleteFunc(lists, func(l tasklist.List) bool { return !l.Shown }), entries, loc), err
}

// entryTasks is those of entries on lists, as tasks numbered from 1, each
// with its list's tag, if it has one, and its due date in loc.
func entryTasks(lists []tasklist.List, entries []tasklist.Entry, loc *time.Location) []tasks.Task {
	var out []tasks.Task
	for i, e := range entries {
		j := slices.IndexFunc(lists, func(l tasklist.List) bool { return l.Name == e.List })
		if j < 0 {
			continue
		}
		d := tasklistDest(lists[j])
		var tags []string
		if d.Tag != "" {
			tags = append(tags, d.Tag)
		}
		// One that is no date, as if typed into the file, is none.
		due, _ := parseDue(e.Due, loc)
		out = append(out, tasks.Task{Number: len(out) + 1, Title: e.Title, Dest: d, Tags: tags, Due: due, Entry: &entries[i], ID: tasklistPrefix + strconv.Itoa(e.ID)})
	}
	return out
}

// Layout of the screen for a task on a tasklist (PF1 on the task screen):
// the tasklist it is on, then its title and due date, to type over.
const (
	teListRow    = 1
	teTitleRow   = 3
	teDueRow     = 4
	teBackRow    = 6
	teNotesRow   = 8
	teTitleLabel = "Title ===>"
	teTitleField = "title"
	teDueField   = "due"

	tePrompt = "Type over the title or due date, then press Enter to save."
)

// entryState is one session's screen for a task on a tasklist.
type entryState struct {
	// entry is the task, with its title and due date as last typed; was is
	// it before.
	entry, was tasklist.Entry

	// shown is the title as its field shows it: cut short, for one longer
	// than the field, as one typed on a wider terminal can be.
	shown string

	// message reports the last key's outcome; isError colors it.
	message string
	isError bool

	// cursorOnDue puts the cursor on the due date, which is what the
	// message is about.
	cursorOnDue bool
}

// startEntry begins editing e.
func startEntry(e tasklist.Entry) entryState { return entryState{entry: e, was: e} }

// buildEntry renders the screen, and where the cursor goes: the title,
// unless the due date is what needs fixing.
func buildEntry(rows, cols int, now time.Time, l *entryState) (go3270.Screen, int, int) {
	screen := titleFields(cols, "TASKLIST TASK", now)
	screen = append(screen, placeLine(teListRow, cols, line{{Content: "On " + l.entry.List, Color: go3270.Turquoise}})...)
	titleCol := len(teTitleLabel) + 1
	l.shown = cutRunes(l.entry.Title, cols-titleCol-2)
	screen = append(screen,
		go3270.Field{Row: teTitleRow, Col: 0, Color: go3270.Turquoise, Content: teTitleLabel},
		go3270.Field{
			Row: teTitleRow, Col: titleCol, Write: true, Name: teTitleField, Content: l.shown,
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the title field at the edge of the screen.
		go3270.Field{Row: teTitleRow, Col: cols - 1},
	)
	dueCol := len(dueLabel) + 1
	screen = append(screen, dueInput(teDueRow, cols, teDueField, l.entry.Due, dueHint)...)
	screen = append(screen, entryNotes(rows, cols, l.entry.Notes)...)
	help := "PF3=Cancel Enter=Save PF4=Notes"
	if d, ok := entryBack(l.entry); ok {
		screen = append(screen, placeLine(teBackRow, cols, backLine(d))...)
		help += " PF6=Stay"
	}
	screen = appendMessageRows(screen, rows, cols, l.message, l.isError, tePrompt, help)
	if l.cursorOnDue {
		return screen, teDueRow, dueCol + 1
	}
	return screen, teTitleRow, titleCol + 1
}

// entryNotes shows as much of notes as fits on the screen for their task.
func entryNotes(rows, cols int, notes string) go3270.Screen {
	screen := placeLine(teNotesRow, cols, line{{Content: "Notes (PF4 edits them)", Color: go3270.Turquoise, Intense: true}})
	if notes == "" {
		return append(screen, placeLine(teNotesRow+1, cols, line{{Content: "  No notes.", Color: go3270.Blue}})...)
	}
	var lines []string
	for _, l := range strings.Split(notes, "\n") {
		lines = append(lines, wrapText(l, cols-4)...)
	}
	fit := max(rows-3-teNotesRow, 1)
	more := len(lines) > fit
	if more {
		lines = lines[:fit-1]
	}
	for i, l := range lines {
		screen = append(screen, placeLine(teNotesRow+1+i, cols, line{{Content: "  " + l, Color: go3270.Green}})...)
	}
	if more {
		screen = append(screen, placeLine(teNotesRow+fit, cols, line{{Content: "  ... PF4 shows the rest.", Color: go3270.Blue}})...)
	}
	return screen
}

// stay has the task stay on its list, rather than go back at midnight.
func (l *entryState) stay(store *tasklist.Store, owner int, logf func(string, ...any)) {
	l.message, l.isError, l.cursorOnDue = "", false, false
	if _, ok := entryBack(l.entry); !ok {
		return
	}
	if err := store.CancelReturn(owner, l.entry.ID); err != nil {
		l.message, l.isError = "Could not have it stay: "+err.Error()+".", true
		return
	}
	logf("had task %q stay on %s", l.was.Title, l.entry.List)
	l.entry.ReturnTo, l.entry.ReturnOn = "", ""
	l.message = "It stays on this list."
}

// keepTyped takes the title and due date typed.
func (l *entryState) keepTyped(values map[string]string) {
	if v, ok := values[teDueField]; ok {
		l.entry.Due = strings.TrimSpace(v)
	}
	// One shown cut short and left alone is not to be cut.
	if v, ok := values[teTitleField]; ok && (l.shown == "" || strings.TrimSpace(v) != strings.TrimSpace(l.shown)) {
		l.entry.Title = strings.TrimSpace(v)
	}
}

// save saves the title and due date typed in store, reporting whether it
// did, and if not, leaving why in l.message.
func (l *entryState) save(values map[string]string, store *tasklist.Store, owner int, logf func(string, ...any)) bool {
	l.message, l.isError, l.cursorOnDue = "", false, false
	l.keepTyped(values)
	if l.entry.Title == "" {
		l.message, l.isError = "Type the task's title.", true
		return false
	}
	if _, err := parseDue(l.entry.Due, time.UTC); err != nil {
		l.message, l.isError, l.cursorOnDue = upperFirst(err.Error())+".", true, true
		return false
	}
	if err := store.Save(owner, l.entry); err != nil {
		logf("changing task %q: %v", l.was.Title, err)
		l.message, l.isError = "Could not save: "+err.Error()+".", true
		return false
	}
	if l.entry.Title != l.was.Title {
		logf("renamed task %q to %q", l.was.Title, l.entry.Title)
	}
	if l.entry.Due != l.was.Due {
		logDue(logf, l.entry.Title, l.entry.Due)
	}
	return true
}

// tasklistDest is l as a list to add tasks to. It has its tag only if its
// tasks are shown.
func tasklistDest(l tasklist.List) tasks.Destination {
	d := tasks.Destination{List: l.Name, Shown: l.Shown, Temporary: l.Temporary}
	if l.Shown {
		d.Tag = l.Tag
	}
	return d
}

// ListTasks are the tasks on the tasklist d, shown or not.
func (u userTasks) ListTasks(d tasks.Destination) ([]tasks.Task, error) {
	now := u.now()
	lists, entries, err := u.tasklists.Load(u.owner)
	if err != nil {
		return nil, err
	}
	lists = slices.DeleteFunc(lists, func(l tasklist.List) bool { return l.Name != d.List })
	return withReturns(withDueTags(entryTasks(lists, entries, now.Location()), now)), nil
}

// Add adds a task at the bottom of the tasklist d.
func (u userTasks) Add(title string, due time.Time, d tasks.Destination) error {
	return u.tasklists.Save(u.owner, tasklist.Entry{Title: title, Due: dueField(due), List: d.List})
}

// drawEntry draws the screen of a task on a tasklist.
func (s *session) drawEntry(now time.Time) frame {
	return newFrame(buildEntry(s.rows, s.cols, now, &s.entry))
}

// keyEntry acts on a key on the screen of a task on a tasklist.
func (s *session) keyEntry(resp go3270.Response) {
	l := &s.entry
	switch resp.AID {
	case go3270.AIDPF3:
		s.mode = modeTasks
	case go3270.AIDEnter:
		if l.save(resp.Values, s.cfg.Tasklists, s.user.ID, s.logf) {
			s.backToTasks("Saved the task.", false)
		}
	case go3270.AIDPF4:
		l.keepTyped(resp.Values)
		l.message, l.isError = "", false
		s.openNotes(l.was.Title, l.entry.Notes)
	case go3270.AIDPF6:
		l.keepTyped(resp.Values)
		l.stay(s.cfg.Tasklists, s.user.ID, s.logf)
	}
}
