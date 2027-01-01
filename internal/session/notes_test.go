// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// TestSplitNotes checks that notes shown and left alone are not changed, on
// any width of screen.
func TestSplitNotes(t *testing.T) {
	for _, notes := range []string{
		"", "one", "one\n\ntwo\n", strings.Repeat("word ", 40), strings.Repeat("x", 200) + " end",
		"  indented " + strings.Repeat("y", 77) + "  \nnext", strings.Repeat(" ", 200), "a" + strings.Repeat(" ", 90) + "b",
		"tab\there \u2603 and more words to wrap about here",
	} {
		for width := 3; width < 140; width++ {
			rows := splitNotes(notes, width)
			if got := joinNotes(rows); got != notes {
				t.Fatalf("width %d: %q became %q", width, notes, got)
			}
			for _, r := range rows {
				if len([]rune(r.text)) > width {
					t.Fatalf("width %d: row %q is too long", width, r.text)
				}
			}
		}
	}
}

// notesRig is a notes screen, drawn, on an 80 by 24 terminal.
type notesRig struct {
	n     notesState
	saved string
	err   error
	was   *string
}

func newNotesRig(notes string) *notesRig {
	r := &notesRig{n: startNotes("Task", notes, go3270.Codepage1047())}
	r.n.build(24, 80, dueNow)
	return r
}

// press sends the page as drawn, with typed (row of the page to its text)
// typed over it, and the cursor on row.
func (r *notesRig) press(aid go3270.AID, row int, typed map[int]string) (back bool, saved *string) {
	screen, _, _ := r.n.build(24, 80, dueNow)
	values := map[string]string{}
	for _, f := range screen {
		if f.Write {
			values[f.Name] = f.Content
		}
	}
	for i, v := range typed {
		values[noteField(r.n.start+i)] = v
	}
	back, saved = r.n.handle(go3270.Response{AID: aid, Row: ntFirstRow + row, Values: values}, func(_ context.Context, was *string, notes string) error {
		r.was = was
		if r.err == nil {
			r.saved = notes
		}
		return r.err
	}, noLog)
	r.n.build(24, 80, dueNow)
	return back, saved
}

// save presses PF4 as press does, and again to confirm it.
func (r *notesRig) save(row int, typed map[int]string) (back bool, saved *string) {
	r.press(go3270.AIDPF4, row, typed)
	return r.press(go3270.AIDPF4, 0, nil)
}

func TestNotesEdit(t *testing.T) {
	url := "https://example.com/" + strings.Repeat("abcdefghi/", 8) // cut within
	full := strings.Repeat("z", 77)
	for _, c := range []struct {
		name, notes string
		edit        func(r *notesRig)
		want        string
	}{
		{"typed", "", func(r *notesRig) { r.save(0, map[int]string{0: "one", 2: "  three"}) }, "one\n\n  three"},
		{"removed", "old", func(r *notesRig) { r.save(0, map[int]string{0: ""}) }, ""},
		{"a long word shortened", url, func(r *notesRig) {
			r.save(0, map[int]string{0: strings.Replace(url[:77], "example", "exmple", 1)})
		}, strings.Replace(url, "example", "exmple", 1)},
		{"not shown", "a \u2603 snowman", func(r *notesRig) { r.save(0, map[int]string{0: "a ? snowmen"}) }, "a \u2603 snowmen"},
		{"line ends", "one\r\ntwo", func(r *notesRig) { r.save(0, map[int]string{1: "2"}) }, "one\n2"},
		{"typed past a row", "", func(r *notesRig) { r.save(0, map[int]string{0: full, 1: "zz end"}) }, full + "zz end"},
		{"past a row at a space", "", func(r *notesRig) { r.save(0, map[int]string{0: full[1:] + " ", 1: "end"}) }, full[1:] + " end"},
		{"inserted", "one\ntwo", func(r *notesRig) {
			r.press(go3270.AIDPF9, 1, nil)
			r.save(0, map[int]string{1: "and"})
		}, "one\nand\ntwo"},
		{"deleted", "one\ntwo\nthree", func(r *notesRig) {
			r.press(go3270.AIDPF5, 1, nil)
			r.save(0, nil)
		}, "one\nthree"},
		{"a line's end deleted", url + "\nnext", func(r *notesRig) {
			r.press(go3270.AIDPF5, 1, nil)
			r.save(0, nil)
		}, url[:77] + "\nnext"},
		{"joined", "one\ntwo", func(r *notesRig) {
			r.press(go3270.AIDPF6, 0, nil)
			r.save(0, nil)
		}, "one two"},
		{"on the second page", strings.Repeat("line\n", 19) + "last", func(r *notesRig) {
			r.press(go3270.AIDPF8, 0, nil)
			r.save(0, map[int]string{0: "LAST"})
		}, strings.Repeat("line\n", 19) + "LAST"},
	} {
		r := newNotesRig(c.notes)
		r.saved = "(not saved)"
		if r.n.unsaved() {
			t.Errorf("%s: unsaved before anything was typed", c.name)
		}
		c.edit(r)
		if r.saved != c.want {
			t.Errorf("%s: saved %q, want %q", c.name, r.saved, c.want)
		}
	}
}

func TestNotesKeys(t *testing.T) {
	typed := map[int]string{0: "two"}
	text := func(r *notesRig) string {
		s, _, _ := r.n.build(24, 80, dueNow)
		return strings.Join(screenText(t, s, 24, 80), "\n")
	}

	// Enter keeps what was typed, and moves down, but saves nothing.
	r := newNotesRig("one")
	r.saved = "(not saved)"
	if back, saved := r.press(go3270.AIDEnter, 0, typed); back || saved != nil || r.saved != "(not saved)" || r.n.ask != askNothing {
		t.Error("Enter saved, left or asked")
	}
	if r.n.notes() != "two" || r.n.cursor != 1 {
		t.Errorf("after Enter: %q, on row %d", r.n.notes(), r.n.cursor)
	}
	if r.press(go3270.AIDEnter, r.n.size-1, nil); r.n.cursor != r.n.size-1 || r.n.start != 0 {
		t.Errorf("Enter on the last row went to row %d, page from %d", r.n.cursor, r.n.start)
	}

	// PF4 asks first, and PF3 there goes back to editing.
	r.press(go3270.AIDPF4, 0, nil)
	if got := text(r); !strings.Contains(got, "Save these notes?") || !strings.Contains(got, "PF4=Save") {
		t.Errorf("the confirmation of saving:\n%s", got)
	}
	if back, _ := r.press(go3270.AIDEnter, 0, nil); back || r.n.ask != askSave {
		t.Error("Enter answered the confirmation")
	}
	if back, _ := r.press(go3270.AIDPF3, 0, nil); back || r.n.ask != askNothing || r.n.notes() != "two" || r.saved != "(not saved)" {
		t.Error("PF3 on the confirmation did not go back to editing")
	}
	if back, saved := r.save(0, nil); !back || saved == nil || *saved != "two" || r.was == nil || *r.was != "one" {
		t.Error("PF4, confirmed, did not save")
	}

	// PF3 asks first only if something was changed.
	r = newNotesRig("one")
	r.saved = "(not saved)"
	if back, _ := r.press(go3270.AIDPF4, 0, nil); back || r.n.ask != askNothing || r.n.message == "" {
		t.Error("PF4 with nothing changed should only say so")
	}
	if back, saved := r.press(go3270.AIDPF3, 0, nil); !back || saved != nil {
		t.Error("PF3 with nothing changed should leave at once")
	}
	if back, _ := r.press(go3270.AIDPF3, 0, typed); back || !strings.Contains(text(r), "Leave without saving?") {
		t.Error("PF3 dropped what was typed without asking")
	}
	if back, _ := r.press(go3270.AIDPF3, 0, nil); back || r.n.notes() != "two" {
		t.Error("a second PF3 did not go back to editing")
	}
	r.press(go3270.AIDPF3, 0, nil)
	if back, saved := r.press(go3270.AIDPF4, 0, nil); !back || saved != nil || r.saved != "(not saved)" {
		t.Error("PF4 did not confirm leaving without saving")
	}

	r = newNotesRig("one")
	if r.press(go3270.AIDPF9, -1, nil); !r.n.isError {
		t.Error("inserted a row with the cursor on none")
	}
	r.err = tasklist.ErrNotesChanged
	if back, _ := r.save(0, typed); back || r.was == nil || *r.was != "one" || !strings.Contains(text(r), "PF4=Replace") {
		t.Error("did not ask about notes changed elsewhere")
	}
	r.err = nil
	if back, saved := r.press(go3270.AIDPF4, 0, nil); !back || saved == nil || *saved != "two" || r.was != nil {
		t.Error("PF4 did not save over them")
	}

	r = newNotesRig("")
	r.err = errors.New("Trello said no")
	if back, _ := r.save(0, typed); back || r.n.ask != askNothing || !strings.Contains(r.n.message, "Trello said no") || r.n.rows[0].text != "two" {
		t.Errorf("a failed save: %q, %+v", r.n.message, r.n.rows[0])
	}
	if got := text(r); !strings.Contains(got, "PF9=Insert") || !strings.Contains(got, "not saved") {
		t.Errorf("the screen:\n%s", got)
	}
	r = newNotesRig("")
	r.n.rows[0].text = strings.Repeat("x", tasklist.MaxNotes+1)
	if back, _ := r.press(go3270.AIDPF4, 1, nil); back || !r.n.isError || r.n.ask != askNothing {
		t.Error("asked to save notes that are too long")
	}
}

// TestNotesStores changes notes on Trello and a tasklist, and checks that
// they move across with their task.
func TestNotesStores(t *testing.T) {
	ctx := context.Background()
	c := newCrossRig(t)
	details := func(id string) tasks.Details {
		d, err := c.u.Details(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	card := c.on(crossWeek)[0]
	if err := c.u.SetNotes(ctx, card, nil, "first"); err != nil {
		t.Fatal(err)
	}
	was := details(card.CardID).Notes
	long := strings.Repeat("caf\u00e9 & tea=1; ", 900) + "end"
	if err := c.u.SetNotes(ctx, card, &was, long); err != nil || details(card.CardID).Notes != long {
		t.Fatalf("on Trello: %v", err)
	}
	if err := c.u.SetNotes(ctx, card, &was, "x"); !errors.Is(err, tasklist.ErrNotesChanged) {
		t.Errorf("changed elsewhere, on Trello: %v", err)
	}
	c.move(card, crossInbox)
	e := c.find(crossInbox, card.Title)
	if e.Entry.Notes != long {
		t.Errorf("moved to a tasklist with notes %.40q", e.Entry.Notes)
	}
	if err := c.u.SetNotes(ctx, e, &was, "x"); !errors.Is(err, tasklist.ErrNotesChanged) {
		t.Errorf("changed elsewhere, on a tasklist: %v", err)
	}
	if err := c.u.SetNotes(ctx, e, nil, "short"); err != nil {
		t.Fatal(err)
	}
	c.move(c.find(crossInbox, card.Title), crossErrands)
	if got := details(card.CardID).Notes; got != "short" {
		t.Errorf("back on Trello with notes %.40q", got)
	}

	put := func(e tasklist.Entry) tasks.Task {
		if _, err := c.u.tasklists.Put(c.u.owner, e); err != nil {
			t.Fatal(err)
		}
		return c.find(crossInbox, e.Title)
	}
	c.move(put(tasklist.Entry{Title: "New", Notes: "line\nline"}), crossWeek)
	if got := details(c.find(crossWeek, "New").CardID).Notes; got != "line\nline" {
		t.Errorf("a new card has notes %q", got)
	}
	// One moved before tasklists had notes left them on its card.
	c.move(put(tasklist.Entry{Title: "Old", Card: card.CardID, Notes: "added"}), crossWeek)
	if got := details(card.CardID).Notes; got != "short\n\nadded" {
		t.Errorf("an old one has notes %q", got)
	}
}
