// Copyright (C) 2026 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
)

// The notes screen (PF4 on a task's own screen) edits a task's notes: for a
// Trello card, its description. Each row is a field, then a mark, which is
// not typed over, if the line goes on in the next row, the terminal having
// no lines longer than its screen.
//
// Notes come from elsewhere, and may hold lines and characters the terminal
// cannot show, so each row keeps its text as it was, and only what is typed
// over changes.
const (
	ntTitleRow = 1
	ntHintRow  = 2
	ntFirstRow = 3
)

// noteEnd is how a row of notes ends.
type noteEnd int

const (
	endLine  noteEnd = iota // its line ends there
	endSpace                // its line goes on in the next row, after a space
	endWord                 // its line goes on in the next row, with none
	noteEnds                // how many there are
)

// noteMarks are what is shown at the right of a row for each.
var noteMarks = [noteEnds]string{endLine: "", endSpace: "+", endWord: "-"}

// noteRow is one row of notes: a line of them, or part of one.
type noteRow struct {
	text string
	end  noteEnd
}

// notesState is one session's notes screen.
type notesState struct {
	title string // the task's
	was   string // the notes before
	rows  []noteRow

	// shows is text as the terminal shows it and sends it back: each
	// character it cannot show is replaced by one.
	shows func(string) string

	width       int // the characters in a row; zero until first drawn
	start, size int // the page: its first row, and how many it has
	cursor      int // the row to put the cursor on

	// leaveArmed is set by PF3 with edits not saved: a second PF3 leaves.
	leaveArmed bool

	// overwrite is set once told that the notes were changed elsewhere: a
	// second Enter saves over them.
	overwrite bool

	message string
	isError bool
}

// startNotes begins editing notes, of the task titled title, on a terminal
// with the code page cp.
func startNotes(title, notes string, cp go3270.Codepage) notesState {
	shows := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if enc := cp.Encode(string(r)); len(enc) == 1 && shown(enc[0]) {
				b.WriteString(cp.Decode(enc))
			} else {
				b.WriteRune(sanitizeReplacement)
			}
		}
		return b.String()
	}
	return notesState{title: title, was: notes, shows: shows}
}

// noteField is the name of row i's field.
func noteField(i int) string { return "note:" + strconv.Itoa(i) }

// splitNotes is notes as rows of up to width characters, which joinNotes
// puts back exactly.
func splitNotes(notes string, width int) []noteRow {
	var out []noteRow
	for _, l := range strings.Split(notes, "\n") {
		r := []rune(l)
		for len(r) > width {
			// At the last space that fits, unless nothing is after it.
			at := min(width, len(r)-2)
			for at > 0 && r[at] != ' ' {
				at--
			}
			if at <= 0 {
				out = append(out, noteRow{string(r[:width]), endWord})
				r = r[width:]
				continue
			}
			out = append(out, noteRow{string(r[:at]), endSpace})
			r = r[at+1:]
		}
		out = append(out, noteRow{string(r), endLine})
	}
	return out
}

// joinNotes is the notes rows hold. A blank row within a line adds nothing.
func joinNotes(rows []noteRow) string {
	var b strings.Builder
	space := false
	for i, r := range rows {
		if r.text != "" {
			if space {
				b.WriteByte(' ')
			}
			b.WriteString(r.text)
			space = r.end == endSpace
		}
		if r.end == endLine {
			space = false
			if i < len(rows)-1 {
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

// mergeTyped is raw, which was shown as was, after it was typed over to be
// typed: what is the same at either end is kept as it is in raw, so that
// characters the terminal cannot show are lost only where it was changed.
func mergeTyped(raw, was, typed string) string {
	r, w, t := []rune(raw), []rune(was), []rune(typed)
	if len(r) != len(w) {
		return typed
	}
	head := 0
	for head < len(w) && head < len(t) && w[head] == t[head] {
		head++
	}
	tail := 0
	for tail < len(w)-head && tail < len(t)-head && w[len(w)-1-tail] == t[len(t)-1-tail] {
		tail++
	}
	return string(r[:head]) + string(t[head:len(t)-tail]) + string(r[len(r)-tail:])
}

// notes is the notes as edited, without the blank rows at the end.
func (n *notesState) notes() string { return trimNotes(joinNotes(n.rows)) }

// trimNotes is s with plain line ends, and without blank lines at its end.
func trimNotes(s string) string {
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), " \n")
}

// unsaved reports whether the notes differ from those before.
func (n *notesState) unsaved() bool { return n.width > 0 && n.notes() != trimNotes(n.was) }

// build renders a page of the notes, and where the cursor goes.
func (n *notesState) build(rows, cols int, now time.Time) (go3270.Screen, int, int) {
	screen := titleFields(cols, "NOTES", now)
	// Each row is an attribute byte, the text, another and the mark.
	if n.width == 0 {
		n.width = cols - 3
		n.rows = splitNotes(strings.ReplaceAll(n.was, "\r\n", "\n"), n.width)
	}
	n.size = max(rows-2-ntFirstRow, 1)
	for len(n.rows) < n.start+n.size {
		n.rows = append(n.rows, noteRow{})
	}
	used := len(n.rows)
	for used > 0 && n.rows[used-1] == (noteRow{}) {
		used--
	}
	pages := max((used+n.size-1)/n.size, n.start/n.size+1)
	info := fmt.Sprintf("page %d of %d", n.start/n.size+1, pages)
	if n.unsaved() {
		info += ", not saved"
	}
	screen = append(screen, placeLine(ntTitleRow, cols, line{{Content: n.title, Color: go3270.White, Intense: true}})...)
	screen = append(screen, placeLine(ntHintRow, cols, line{
		{Content: "At the right: + line goes on below, - with no space.", Color: go3270.Blue},
		{Content: info, Color: go3270.Turquoise},
	})...)
	for j := range n.size {
		i, row := n.start+j, ntFirstRow+j
		r := n.rows[i]
		screen = append(screen,
			go3270.Field{Row: row, Col: 0, Write: true, Name: noteField(i), Content: n.shows(r.text), KeepSpaces: true, Color: go3270.Green},
			// Skipped, so that typing past the end goes on in the next row.
			go3270.Field{Row: row, Col: n.width + 1, Autoskip: true, Content: noteMarks[r.end], Color: go3270.Yellow},
		)
	}
	screen = appendMessageRows(screen, rows, cols, n.message, n.isError,
		"Type over the notes; Enter saves. PF4, PF5 and PF6 act on the cursor's row.",
		"PF3=Back Enter=Save PF4=Insert PF5=Delete PF6=Join/Split PF7=Up PF8=Down")
	return screen, ntFirstRow + min(max(n.cursor-n.start, 0), n.size-1), 1
}

// take takes what was typed on the page.
func (n *notesState) take(values map[string]string) {
	clean := func(s string) string { return strings.TrimRight(s, " ") }
	filled := false // the row before was typed to its end
	for i := n.start; i < min(n.start+n.size, len(n.rows)); i++ {
		r := &n.rows[i]
		v, ok := values[noteField(i)]
		was := n.shows(r.text)
		v = strings.ReplaceAll(v, "\x00", "")
		if !ok || clean(v) == clean(was) {
			filled = false
			continue
		}
		if filled && r.text == "" {
			// Typed on from the row before, it is the same line, which
			// ends where this row did.
			before := &n.rows[i-1]
			if before.end == endLine {
				before.end = endWord
				if utf8.RuneCountInString(before.text) < n.width {
					before.end = endSpace // the last typed was a space
				}
			}
		}
		r.text = clean(mergeTyped(r.text, was, clean(v)))
		filled = utf8.RuneCountInString(v) >= n.width
	}
}

// handle acts on a key on the notes screen, returning whether to go back to
// the task, and if they were saved, the notes. Enter saves them with save,
// which is given what they were before, or nil to save over whatever they
// are. PF3 leaves, a second time with edits not saved, PF4 inserts a blank
// row above the cursor's, PF5 deletes the cursor's, PF6 changes whether its
// line goes on in the next, and PF7 and PF8 page.
func (n *notesState) handle(resp go3270.Response, save func(ctx context.Context, was *string, notes string) error, logf func(string, ...any)) (back bool, saved *string) {
	armed, overwrite := n.leaveArmed, n.overwrite
	n.message, n.isError, n.leaveArmed, n.overwrite = "", false, false, false
	fail := func(message string) (bool, *string) {
		n.message, n.isError = message, true
		return false, nil
	}
	n.take(resp.Values)
	at := n.start + resp.Row - ntFirstRow
	onRow := resp.Row >= ntFirstRow && resp.Row < ntFirstRow+n.size
	if onRow {
		n.cursor = at
	}

	switch resp.AID {
	case go3270.AIDPF3:
		if n.unsaved() && !armed {
			n.leaveArmed = true
			return fail("Not saved: press Enter to save, or PF3 again to leave without saving.")
		}
		return true, nil
	case go3270.AIDPF4, go3270.AIDPF5, go3270.AIDPF6:
		if !onRow {
			return fail("Put the cursor on a row of the notes first.")
		}
		inLine := at > 0 && n.rows[at-1].end != endLine // it goes on from the row before
		switch resp.AID {
		case go3270.AIDPF4:
			// Within a line, the new row is part of it.
			r := noteRow{}
			if inLine {
				r.end = endSpace
			}
			n.rows = slices.Insert(n.rows, at, r)
		case go3270.AIDPF5:
			if inLine && n.rows[at].end == endLine {
				n.rows[at-1].end = endLine // else the next line would join on
			}
			n.rows = slices.Delete(n.rows, at, at+1)
		case go3270.AIDPF6:
			n.rows[at].end = (n.rows[at].end + 1) % noteEnds
		}
	case go3270.AIDPF7:
		n.start = max(n.start-n.size, 0)
		n.cursor = n.start
	case go3270.AIDPF8:
		if n.start+n.size < len(n.rows) || n.rows[len(n.rows)-1].text != "" {
			n.start += n.size
			n.cursor = n.start
		}
	case go3270.AIDEnter:
		if !n.unsaved() {
			return true, nil
		}
		notes := n.notes()
		if c := utf8.RuneCountInString(notes); c > tasklist.MaxNotes {
			return fail(fmt.Sprintf("Notes can be at most %d characters; these are %d.", tasklist.MaxNotes, c))
		}
		was := &n.was
		if overwrite {
			was = nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), taskChangeTimeout)
		defer cancel()
		err := save(ctx, was, notes)
		if errors.Is(err, tasklist.ErrNotesChanged) {
			n.overwrite = true
			return fail("Changed elsewhere since you opened them. Enter again replaces them; PF3 leaves.")
		}
		if err != nil {
			logf("changing the notes of task %q: %v", n.title, err)
			return fail("Could not save: " + err.Error() + ".")
		}
		logf("changed the notes of task %q", n.title)
		return true, &notes
	}
	return false, nil
}
