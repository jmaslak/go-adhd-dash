// Copyright (C) 2026-2027 Joelle Maslak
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

// noteAsk is what a confirmation over the notes screen asks.
type noteAsk int

const (
	askNothing   noteAsk = iota // none is up: the notes are being edited
	askSave                     // whether to save them
	askOverwrite                // whether to save over a change made elsewhere
	askLeave                    // whether to leave without saving
)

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

	// ask is the confirmation shown in place of the notes, if any, so that
	// one stray key neither saves the notes nor loses them.
	ask noteAsk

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

// buildAsk renders the confirmation that n.ask is.
func (n *notesState) buildAsk(rows, cols int, now time.Time) go3270.Screen {
	question, note, key := "Save these notes?", "They will replace the task's notes as they were.", "Save"
	switch n.ask {
	case askOverwrite:
		question, note, key = "Replace the notes changed elsewhere?", "They changed since you opened them. Saving yours loses that change.", "Replace"
	case askLeave:
		question, note, key = "Leave without saving?", "What you changed in these notes will be lost.", "Discard"
	}
	screen := titleFields(cols, "NOTES", now)
	screen = append(screen, placeLine(2, cols, line{{Content: question, Color: go3270.Yellow, Intense: true}})...)
	screen = append(screen, placeLine(4, cols, line{{Content: n.title, Color: go3270.White}})...)
	screen = append(screen, placeLine(6, cols, line{{Content: note, Color: go3270.Turquoise}})...)
	screen = append(screen, placeLine(rows-2, cols, line{{
		Content: "Press PF4 to " + strings.ToLower(key) + ", or PF3 to go back to editing.", Color: go3270.White, Intense: true,
	}})...)
	return append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Back PF4="+key, cols-1)})
}

// build renders a page of the notes, or the confirmation over them, and
// where the cursor goes.
func (n *notesState) build(rows, cols int, now time.Time) (go3270.Screen, int, int) {
	if n.ask != askNothing {
		return n.buildAsk(rows, cols, now), rows - 1, 0
	}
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
		"Type over the notes; PF4 saves. PF5, PF6 and PF9 act on the cursor's row.",
		"PF3=Exit PF4=Save PF5=Delete PF6=Join/Split PF7=Up PF8=Down PF9=Insert")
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
// the task, and if they were saved, the notes. PF4 saves them with save,
// once confirmed; save is given what they were before, or nil to save over
// whatever they are. PF3 leaves, once confirmed if there are edits not
// saved. PF5 deletes the cursor's row, PF6 changes whether its line goes on
// in the next, PF7 and PF8 page, and PF9 inserts a blank row above the
// cursor's. Enter only moves to the next row, as it is pressed out of habit
// at the end of a line.
func (n *notesState) handle(resp go3270.Response, save func(ctx context.Context, was *string, notes string) error, logf func(string, ...any)) (back bool, saved *string) {
	if n.ask != askNothing {
		return n.answer(resp.AID, save, logf)
	}
	n.message, n.isError = "", false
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
		if !n.unsaved() {
			return true, nil
		}
		n.ask = askLeave
	case go3270.AIDPF4:
		if !n.unsaved() {
			n.message = "Nothing changed."
			return false, nil
		}
		if c := utf8.RuneCountInString(n.notes()); c > tasklist.MaxNotes {
			return fail(fmt.Sprintf("Notes can be at most %d characters; these are %d.", tasklist.MaxNotes, c))
		}
		n.ask = askSave
	case go3270.AIDPF5, go3270.AIDPF6, go3270.AIDPF9:
		if !onRow {
			return fail("Put the cursor on a row of the notes first.")
		}
		inLine := at > 0 && n.rows[at-1].end != endLine // it goes on from the row before
		switch resp.AID {
		case go3270.AIDPF5:
			if inLine && n.rows[at].end == endLine {
				n.rows[at-1].end = endLine // else the next line would join on
			}
			n.rows = slices.Delete(n.rows, at, at+1)
		case go3270.AIDPF6:
			n.rows[at].end = (n.rows[at].end + 1) % noteEnds
		case go3270.AIDPF9:
			// Within a line, the new row is part of it.
			r := noteRow{}
			if inLine {
				r.end = endSpace
			}
			n.rows = slices.Insert(n.rows, at, r)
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
		if onRow {
			n.cursor = min(at+1, n.start+n.size-1)
		}
	}
	return false, nil
}

// answer acts on a key on the confirmation that is up, returning what handle
// does. Only PF4 does what it asks; PF3 goes back to editing, with what was
// typed kept; any other key leaves it up. Notes found changed elsewhere are
// asked about in turn, and any other failure is told on the notes screen.
func (n *notesState) answer(aid go3270.AID, save func(ctx context.Context, was *string, notes string) error, logf func(string, ...any)) (back bool, saved *string) {
	asked := n.ask
	switch aid {
	case go3270.AIDPF3:
		n.ask = askNothing
		return false, nil
	case go3270.AIDPF4:
	default:
		return false, nil
	}
	n.ask = askNothing
	if asked == askLeave {
		return true, nil
	}
	was := &n.was
	if asked == askOverwrite {
		was = nil
	}
	notes := n.notes()
	ctx, cancel := context.WithTimeout(context.Background(), taskChangeTimeout)
	defer cancel()
	err := save(ctx, was, notes)
	if errors.Is(err, tasklist.ErrNotesChanged) {
		n.ask = askOverwrite
		return false, nil
	}
	if err != nil {
		logf("changing the notes of task %q: %v", n.title, err)
		n.message, n.isError = "Could not save: "+err.Error()+".", true
		return false, nil
	}
	logf("changed the notes of task %q", n.title)
	return true, &notes
}

// openNotes opens the notes screen for the task, called title, on the
// screen shown, to come back to it.
func (s *session) openNotes(title, notes string) {
	s.notesOf, s.mode, s.notes = s.mode, modeNotes, startNotes(title, notes, s.codepage)
}

// drawNotes draws the notes screen.
func (s *session) drawNotes(now time.Time) frame {
	return newFrame(s.notes.build(s.rows, s.cols, now))
}

// keyNotes acts on a key on the notes screen.
func (s *session) keyNotes(resp go3270.Response) {
	src := s.taskSource()
	back, saved := s.notes.handle(resp, func(ctx context.Context, was *string, notes string) error {
		if src == nil {
			return errors.New("changing notes is not available")
		}
		return src.SetNotes(ctx, s.tasks.detailsOf, was, notes)
	}, s.logf)
	if back {
		s.mode = s.notesOf
	}
	if saved != nil {
		s.notesSaved(*saved)
	}
}

// notesSaved shows notes, as saved, on the task's own screen, and says so
// there.
func (s *session) notesSaved(notes string) {
	const said = "Saved the notes."
	if s.notesOf == modeEntry {
		l := &s.entry
		l.entry.Notes, l.was.Notes, l.message, l.isError = notes, notes, said, false
		return
	}
	d := &s.taskDetails
	d.details.Notes, d.message, d.isError = notes, said, false
	// As Trello has them now: if it tidied them, editing them again would
	// find them changed.
	if fresh := startDetails(s.cfg.screenBackend(s.user), s.tasks.detailsOf); fresh.err == nil {
		d.details = fresh.details
	}
}
