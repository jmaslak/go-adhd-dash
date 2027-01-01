// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// crossRig is a returnsRig with the tasklists Inbox and Tonight, which is
// temporary, as its Trello list Today is.
type crossRig struct {
	*returnsRig
	t      *testing.T
	u      userTasks
	clock  time.Time
	r      *returnRunner
	logged []string
}

var (
	crossToday   = tasks.Destination{BoardID: "b-work", Board: "Work", ListID: "l-today", List: "Today"}
	crossWeek    = tasks.Destination{BoardID: "b-work", Board: "Work", ListID: "l-week", List: "This week"}
	crossErrands = tasks.Destination{BoardID: "b-home", Board: "Home", ListID: "l-errands", List: "Errands"}
	crossInbox   = tasklistDest(tasklist.List{Name: "Inbox"})
	crossTonight = tasklistDest(tasklist.List{Name: "Tonight"})
)

func newCrossRig(t *testing.T) *crossRig {
	t.Helper()
	c := &crossRig{returnsRig: newReturnsRig(t), t: t}
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	c.clock = time.Date(2026, 12, 29, 15, 0, 0, 0, denver)
	c.fake.Now = func() time.Time { return c.clock }
	c.u = c.cfg.ownTasks(&c.user).(userTasks)
	c.u.now = func() time.Time { return c.clock }
	was, err := c.u.tasklists.Lists(c.u.owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.u.tasklists.SetLists(c.u.owner, was, append(slices.Clone(was), tasklist.List{Name: "Tonight", Shown: true, Temporary: true})); err != nil {
		t.Fatal(err)
	}
	c.r = newReturnRunner(c.cfg, func(f string, a ...any) { c.logged = append(c.logged, f) })
	return c
}

// on is the tasks on d, a Trello list or tasklist.
func (c *crossRig) on(d tasks.Destination) []tasks.Task {
	c.t.Helper()
	ts, err := c.u.Cards(context.Background(), d)
	if err != nil {
		c.t.Fatal(err)
	}
	return ts
}

// find is the task on d titled title.
func (c *crossRig) find(d tasks.Destination, title string) tasks.Task {
	c.t.Helper()
	ts := c.on(d)
	i := slices.IndexFunc(ts, func(t tasks.Task) bool { return t.Title == title })
	if i < 0 {
		c.t.Fatalf("%q is not on %s: %+v", title, d, ts)
	}
	return ts[i]
}

func (c *crossRig) has(d tasks.Destination, title string) bool {
	c.t.Helper()
	return slices.ContainsFunc(c.on(d), func(t tasks.Task) bool { return t.Title == title })
}

func (c *crossRig) move(t tasks.Task, d tasks.Destination) {
	c.t.Helper()
	if err := c.u.Move(context.Background(), t, d); err != nil {
		c.t.Fatal(err)
	}
}

func (c *crossRig) midnight() {
	y, m, d := c.clock.Date()
	c.clock = time.Date(y, m, d+1, 0, 0, 0, 0, c.clock.Location())
	c.r.run(context.Background(), c.clock)
}

// TestCrossMove moves a card to a tasklist and back, and a tasklist's own
// task to Trello.
func TestCrossMove(t *testing.T) {
	ctx := context.Background()
	c := newCrossRig(t)
	trello := c.cfg.tasksFor(&c.user)
	card := c.on(crossWeek)[0]
	due := time.Date(2026, 12, 30, 17, 0, 0, 0, c.clock.Location())
	if err := trello.SetDue(ctx, card, due); err != nil {
		t.Fatal(err)
	}
	card = c.find(crossWeek, card.Title)
	c.move(card, crossInbox)
	if c.has(crossWeek, card.Title) {
		t.Error("the card is still on its list")
	}
	listed := c.find(crossInbox, card.Title)
	if listed.Entry.Due != "2026-12-30" || listed.Entry.Card != card.CardID || listed.Back != nil {
		t.Errorf("on the tasklist: %+v", listed.Entry)
	}
	if d, err := trello.Details(ctx, card.CardID); err != nil || d.DueComplete {
		t.Errorf("the card was marked complete: %+v, %v", d, err)
	}

	// Back at Trello, it is the same card, with its time of day.
	c.move(listed, crossErrands)
	back := c.find(crossErrands, card.Title)
	if back.CardID != card.CardID || !back.Due.Equal(due) || c.has(crossInbox, card.Title) {
		t.Errorf("back as %+v", back)
	}
	n := len(c.on(crossErrands))
	if err := c.u.Move(ctx, listed, crossErrands); err == nil || len(c.on(crossErrands)) != n {
		t.Errorf("moved one no longer on the tasklist: %v", err)
	}

	// Edited while it was away, the card takes the changes.
	c.move(back, crossInbox)
	e := *c.find(crossInbox, card.Title).Entry
	e.Title, e.Due = "Renamed", ""
	if err := c.u.tasklists.Save(c.u.owner, e); err != nil {
		t.Fatal(err)
	}
	c.move(c.find(crossInbox, "Renamed"), crossWeek)
	if got := c.find(crossWeek, "Renamed"); got.CardID != card.CardID || !got.Due.IsZero() {
		t.Errorf("edited: %+v", got)
	}

	// One made on a tasklist becomes a new card.
	if err := c.u.tasklists.Save(c.u.owner, tasklist.Entry{Title: "Call", Due: "2026-12-31"}); err != nil {
		t.Fatal(err)
	}
	c.move(c.find(crossInbox, "Call"), crossWeek)
	if got := c.find(crossWeek, "Call"); dueField(got.Due, c.clock.Location()) != "2026-12-31" || c.has(crossInbox, "Call") {
		t.Errorf("a new card: %+v", got)
	}

	// With Trello failing, everything stays where it was.
	card = c.on(crossWeek)[0]
	if err := c.u.tasklists.Save(c.u.owner, tasklist.Entry{Title: "Stay"}); err != nil {
		t.Fatal(err)
	}
	stay := c.find(crossInbox, "Stay")
	c.down.Store(true)
	if c.u.Move(ctx, stay, crossWeek) == nil {
		t.Error("moved to Trello while it was down")
	}
	c.down.Store(false)
	if !c.has(crossInbox, "Stay") || c.has(crossWeek, "Stay") {
		t.Error("a failed move moved it")
	}
}

// shelveFails is a Trello that will not archive, and finds the card or not.
type shelveFails struct {
	*fakeTasks
	why     string
	findErr error
	looked  *bool // set once looked for, which finds it
}

func (s shelveFails) Shelve(context.Context, tasks.Task) error { return errors.New("Trello said no") }

func (s shelveFails) Find(context.Context, string, string) (tasks.Task, string, error) {
	if !*s.looked {
		*s.looked = true
		return tasks.Task{}, "", nil
	}
	return tasks.Task{}, s.why, s.findErr
}

// TestShelveFails checks that a task is taken off its tasklist again only
// when its card is known to be there still.
func TestShelveFails(t *testing.T) {
	for _, c := range []struct {
		trello shelveFails
		left   int
	}{
		{shelveFails{fakeTasks: &fakeTasks{}}, 0},
		{shelveFails{fakeTasks: &fakeTasks{}, why: "it is completed"}, 1},
		{shelveFails{fakeTasks: &fakeTasks{}, findErr: errors.New("timed out")}, 1},
	} {
		store := &tasklist.Store{Dir: t.TempDir()}
		c.trello.looked = new(bool)
		u := userTasks{owner: 1, tasklists: store, trello: c.trello, now: func() time.Time { return dueNow }}
		if err := u.Move(t.Context(), tasks.Task{Title: "Card", CardID: "c1"}, crossInbox); err == nil {
			t.Error("said it was moved")
		}
		if _, entries, err := store.Load(1); err != nil || len(entries) != c.left {
			t.Errorf("%+v: left %+v, %v", c.trello, entries, err)
		}
	}
}

// TestCrossReturn moves tasks across to temporary lists, and checks that
// they go back across at midnight.
func TestCrossReturn(t *testing.T) {
	c := newCrossRig(t)
	card, chained := c.on(crossErrands)[0], c.on(crossErrands)[1]
	c.r.run(context.Background(), c.clock)
	c.move(card, crossTonight)
	if got := c.find(crossTonight, card.Title); got.Back == nil || got.Back.ListID != crossErrands.ListID || !slices.Contains(got.Tags, "back to Errands") {
		t.Errorf("a card on a temporary tasklist: %+v", got)
	}
	for _, title := range []string{"Call", "Stay"} {
		if err := c.u.tasklists.Save(c.u.owner, tasklist.Entry{Title: title}); err != nil {
			t.Fatal(err)
		}
		c.move(c.find(crossInbox, title), crossToday)
	}
	call := c.find(crossToday, "Call")
	if call.Back == nil || call.Back.List != "Inbox" {
		t.Errorf("a task on a temporary Trello list: %+v", call)
	}
	if err := c.u.CancelReturn(c.find(crossToday, "Stay")); err != nil {
		t.Fatal(err)
	}
	// Across and across again, from one temporary list to another: both
	// go back to where they first were.
	c.move(chained, crossToday)
	c.move(c.find(crossToday, chained.Title), crossTonight)
	c.move(call, crossTonight)
	if got := c.find(crossTonight, chained.Title); got.Back == nil || got.Back.ListID != crossErrands.ListID {
		t.Errorf("a card moved twice: %+v", got)
	}
	if got := c.find(crossTonight, "Call"); got.Back == nil || got.Back.List != "Inbox" {
		t.Errorf("a task moved twice: %+v", got)
	}
	c.move(c.find(crossTonight, "Call"), crossToday)

	// A look at Trello does not lose where the one there goes back to.
	c.clock = c.clock.Add(syncInterval)
	c.r.run(context.Background(), c.clock)
	c.midnight()
	if got := c.find(crossErrands, card.Title); got.CardID != card.CardID {
		t.Errorf("went back as another card: %+v", got)
	}
	if !c.has(crossErrands, chained.Title) || !c.has(crossInbox, "Call") || c.has(crossToday, "Call") || !c.has(crossToday, "Stay") || len(c.on(crossTonight)) != 0 {
		t.Errorf("after midnight, logged %q", c.logged)
	}
	kept, err := c.cfg.Returns.List(c.u.owner)
	if err != nil || len(kept) != 0 {
		t.Errorf("still to go back: %+v, %v", kept, err)
	}

	// With the tasklist gone, it stays.
	if err := c.u.tasklists.Save(c.u.owner, tasklist.Entry{Title: "Orphan"}); err != nil {
		t.Fatal(err)
	}
	c.move(c.find(crossInbox, "Orphan"), crossToday)
	c.move(c.find(crossInbox, "Call"), crossWeek)
	was, err := c.u.tasklists.Lists(c.u.owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.u.tasklists.SetLists(c.u.owner, was, []tasklist.List{{}, was[1]}); err != nil {
		t.Fatal(err)
	}
	c.midnight()
	if !c.has(crossToday, "Orphan") {
		t.Error("lost a task whose tasklist is gone")
	}
}

// TestCrossMoveScreen checks that both kinds of task are offered both kinds
// of list, and are told what becomes of a card, and that a long title from
// Trello is not cut by looking at it.
func TestCrossMoveScreen(t *testing.T) {
	c := newCrossRig(t)
	card := c.on(crossWeek)[0]
	m := startMove(c.u, []tasks.Task{card})
	for _, id := range []string{crossInbox.ListID, crossErrands.ListID} {
		if !slices.ContainsFunc(m.dests, func(d tasks.Destination) bool { return d.ListID == id }) {
			t.Errorf("not offered %s", id)
		}
	}
	confirm := func(moving tasks.Task, d tasks.Destination) string {
		m := startMove(c.u, []tasks.Task{moving})
		m.picked, m.confirming = d.ListID, true
		s, _, _ := buildMoveTask(24, 80, dueNow, &m)
		return strings.Join(screenText(t, s, 24, 80), "\n")
	}
	if text := confirm(card, crossTonight); !strings.Contains(text, "Trello cards are archived") || !strings.Contains(text, "is temporary") || strings.Contains(text, "not shown here") {
		t.Errorf("to a tasklist:\n%s", text)
	}
	if text := confirm(card, crossErrands); strings.Contains(text, "archived") || !strings.Contains(text, "not shown here") {
		t.Errorf("to another Trello list:\n%s", text)
	}

	long := strings.Repeat("long title ", 12) + "end"
	store := c.u.tasklists
	id, err := store.Put(c.u.owner, tasklist.Entry{Title: long})
	if err != nil {
		t.Fatal(err)
	}
	e, err := store.Get(c.u.owner, id)
	if err != nil {
		t.Fatal(err)
	}
	l := startEntry(e)
	s, _, _ := buildEntry(24, 80, dueNow, &l)
	values := map[string]string{teDueField: "2027-01-01"}
	for _, f := range s {
		if f.Name == teTitleField {
			values[teTitleField] = f.Content
		}
	}
	if !l.save(values, store, c.u.owner, noLog) {
		t.Fatal(l.message)
	}
	if e, err := store.Get(c.u.owner, id); err != nil || e.Title != long || e.Due != "2027-01-01" {
		t.Errorf("saved %+v, %v", e, err)
	}
}
