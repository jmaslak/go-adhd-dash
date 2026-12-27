// Copyright (C) 2026 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/faketrello"
	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// returnsRig is a server's configuration with one user, in Denver, whose
// Trello is a fake that fails while down is set.
type returnsRig struct {
	cfg  Config
	user users.User
	down atomic.Bool
	fake *faketrello.Server
}

func newReturnsRig(t *testing.T) *returnsRig {
	t.Helper()
	rig := &returnsRig{}
	// Its cards are older than any test's day.
	fake := faketrello.New(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	rig.fake = fake
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rig.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "users.json")
	if err := faketrello.Seed(context.Background(), path, "demo", "dashdemo"); err != nil {
		t.Fatal(err)
	}
	store := users.NewStore(path)
	if err := store.Update(func(list *[]users.User, _ func() int) error {
		i := slices.IndexFunc(*list, func(u users.User) bool { return u.Name == "demo" })
		for j, l := range (*list)[i].Trello.Lists {
			(*list)[i].Trello.Lists[j].Temporary = l.ListID == "l-today"
		}
		(*list)[i].Preferences.TimeZone = "America/Denver"
		rig.user = (*list)[i]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	kept, err := returns.New(openDB(t))
	if err != nil {
		t.Fatal(err)
	}
	rig.cfg = Config{
		Users: store, TaskPool: tasks.NewPool(), TrelloBaseURL: srv.URL + "/",
		Tasklists: &tasklist.Store{Dir: t.TempDir()}, Returns: kept,
	}
	return rig
}

// TestRunReturns moves a card and a tasklist task until midnight, and checks
// that they go back then where the user is, not where the server is, and
// that a card Trello would not move is tried again.
func TestRunReturns(t *testing.T) {
	ctx := context.Background()
	rig := newReturnsRig(t)
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	afternoon := time.Date(2026, 12, 29, 15, 0, 0, 0, denver)
	u := rig.cfg.ownTasks(&rig.user).(userTasks)
	u.now = func() time.Time { return afternoon }

	was, err := u.tasklists.Lists(u.owner)
	if err != nil {
		t.Fatal(err)
	}
	inbox := was[0]
	if err := u.tasklists.SetLists(u.owner, was, append(slices.Clone(was), tasklist.List{Name: "Tonight", Shown: true, Temporary: true})); err != nil {
		t.Fatal(err)
	}
	if err := u.tasklists.Save(u.owner, tasklist.Entry{Title: "Call", List: inbox.Name}); err != nil {
		t.Fatal(err)
	}
	_, entries, err := u.tasklists.Load(u.owner)
	if err != nil {
		t.Fatal(err)
	}
	call := tasks.Task{Title: "Call", Entry: &entries[0], Dest: tasklistDest(inbox), CardID: tasklistCard + "1"}
	if err := u.Move(ctx, call, tasklistDest(tasklist.List{Name: "Tonight"})); err != nil {
		t.Fatal(err)
	}

	today := tasks.Destination{BoardID: "b-work", Board: "Work", ListID: "l-today", List: "Today"}
	errands := tasks.Destination{BoardID: "b-home", Board: "Home", ListID: "l-errands", List: "Errands"}
	cards, err := rig.cfg.tasksFor(&rig.user).Cards(ctx, errands)
	if err != nil {
		t.Fatal(err)
	}
	card := cards[0]
	card.Dest = errands
	if err := u.Move(ctx, card, today); err != nil {
		t.Fatal(err)
	}

	where := func() (string, string) {
		t.Helper()
		_, entries, err := u.tasklists.Load(u.owner)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range []tasks.Destination{today, errands} {
			cards, err := rig.cfg.tasksFor(&rig.user).Cards(ctx, d)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(cards, func(c tasks.Task) bool { return c.CardID == card.CardID }) {
				return entries[0].List, d.List
			}
		}
		return entries[0].List, "nowhere"
	}
	check := func(when, entry, on string) {
		t.Helper()
		if e, c := where(); e != entry || c != on {
			t.Errorf("%s: task on %s, card on %s; want %s, %s", when, e, c, entry, on)
		}
	}

	var logged []string
	r := newReturnRunner(rig.cfg, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	midnight := time.Date(2026, 12, 30, 0, 0, 0, 0, denver)
	// Midnight UTC has been and gone by then.
	r.run(ctx, midnight.Add(-time.Minute).UTC())
	check("before midnight", "Tonight", "Today")

	rig.down.Store(true)
	r.run(ctx, midnight.UTC())
	r.run(ctx, midnight.Add(time.Minute).UTC())
	rig.down.Store(false)
	check("Trello down", inbox.Name, "Today")
	if n := len(logged); n != 3 || !strings.Contains(logged[1], "finding") || !strings.Contains(logged[2], "moving tasks back") {
		t.Errorf("logged %q", logged)
	}
	r.run(ctx, midnight.Add(returnsRetry).UTC())
	check("tried again", inbox.Name, "Errands")
	if kept, err := rig.cfg.Returns.List(u.owner); len(kept) != 0 || err != nil {
		t.Errorf("still kept: %+v, %v", kept, err)
	}
}

// failMove is a backend whose moves fail while fail is set.
type failMove struct {
	*fakeTasks
	lists []tasks.Destination
	fail  bool
}

func (f *failMove) Destinations() ([]tasks.Destination, error) { return f.lists, nil }

func (f *failMove) Move(context.Context, tasks.Task, tasks.Destination) error {
	if f.fail {
		return errors.New("Trello said no")
	}
	return nil
}

// TestMoveCardKeeps checks when where a card goes back to is kept.
func TestMoveCardKeeps(t *testing.T) {
	ctx := context.Background()
	kept, err := returns.New(openDB(t))
	if err != nil {
		t.Fatal(err)
	}
	home := tasks.Destination{BoardID: "b", Board: "Home", ListID: "l1", List: "Errands"}
	today := tasks.Destination{BoardID: "b", Board: "Home", ListID: "l2", List: "Today", Tag: "today", Temporary: true}
	tonight := tasks.Destination{BoardID: "b", Board: "Home", ListID: "l3", List: "Tonight", Temporary: true}
	card := tasks.Task{Title: "Card", CardID: "c1", Tags: []string{"today"}, Dest: today}
	remote := &failMove{fakeTasks: &fakeTasks{snap: tasks.Snapshot{Tasks: []tasks.Task{card}, Fetched: dueNow}}, lists: []tasks.Destination{today, tonight}, fail: true}
	u := userTasks{owner: 1, trello: remote, returns: kept, now: func() time.Time { return dueNow }}
	from := card
	from.Dest = home
	count := func(want int) []returns.Return {
		t.Helper()
		got, err := kept.List(1)
		if err != nil || len(got) != want {
			t.Fatalf("kept %+v, %v; want %d", got, err, want)
		}
		return got
	}

	if u.Move(ctx, from, today) == nil {
		t.Error("a failed move succeeded")
	}
	count(0)
	remote.fail = false
	if err := u.Move(ctx, from, today); err != nil {
		t.Fatal(err)
	}
	if got := count(1)[0]; got.Day != "2026-12-30" || got.At != "l2" || got.To != home {
		t.Errorf("kept %+v", got)
	}

	// It is shown, on the task screen and its own, and PF6 there ends it.
	shown := u.Snapshot().Tasks[0]
	if !slices.Contains(shown.Tags, "back to Errands") || shown.Back == nil || len(remote.snap.Tasks[0].Tags) != 1 {
		t.Fatalf("shown as %+v", shown)
	}
	if text := fmt.Sprint(backLine(*shown.Back)); !strings.Contains(text, "Goes back to Home / Errands at midnight.") {
		t.Error(text)
	}
	d := taskDetailsState{task: shown}
	d.stay(u, noLog)
	if d.isError || d.task.Back != nil || u.Snapshot().Tasks[0].Back != nil {
		t.Errorf("PF6: %q, %+v", d.message, d.task)
	}
	count(0)

	// Moved on to another temporary list, it goes back to the first.
	if err := u.Move(ctx, from, today); err != nil {
		t.Fatal(err)
	}
	if err := u.Move(ctx, card, tonight); err != nil {
		t.Fatal(err)
	}
	if got := count(1)[0]; got.To != home || got.At != "l3" {
		t.Errorf("kept %+v", got)
	}

	// Moved again, a failure keeps what was kept, and for good drops it.
	if err := u.Move(ctx, from, today); err != nil {
		t.Fatal(err)
	}
	remote.fail = true
	if u.Move(ctx, card, home) == nil || u.Move(ctx, card, home) == nil {
		t.Error("a failed move succeeded")
	}
	if got := count(1)[0]; got.To != home {
		t.Errorf("kept %+v", got)
	}
	remote.fail = false
	if err := u.Move(ctx, card, home); err != nil {
		t.Fatal(err)
	}
	count(0)
}

// TestMoveScreenReturn checks what the confirmation says of a temporary
// list, and a tasklist task's own screen.
func TestMoveScreenReturn(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	was, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetLists(1, was, append(slices.Clone(was), tasklist.List{Name: "Tonight", Shown: true, Temporary: true})); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(1, tasklist.Entry{Title: "Call", List: was[0].Name}); err != nil {
		t.Fatal(err)
	}
	u := userTasks{owner: 1, tasklists: store, now: func() time.Time { return dueNow }}
	tp := &taskPageState{}
	m := startMove(u, u.Snapshot().Tasks)
	m.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{"dest:" + tasklistCard + "Tonight": "S"}}, u, tp, noLog)
	s, _, _ := buildMoveTask(24, 80, dueNow, &m)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !m.confirming || !strings.Contains(text, "That list is temporary") {
		t.Fatalf("confirmation:\n%s", text)
	}
	if back, said, isError := m.handle(go3270.Response{AID: go3270.AIDPF4}, u, tp, noLog); !back || isError {
		t.Errorf("PF4: %v, %q", back, said)
	}
	task := u.Snapshot().Tasks[0]
	if task.Dest.List != "Tonight" || !slices.Contains(task.Tags, "back to "+was[0].Name) {
		t.Fatalf("moved: %+v", task)
	}

	l := startEntry(*task.Entry)
	s, _, _ = buildEntry(24, 80, dueNow, l)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "at midnight. PF6 has it stay.") || !strings.Contains(text, "PF6=Stay") {
		t.Errorf("its screen:\n%s", text)
	}
	l.stay(store, 1, noLog)
	if l.isError || u.Snapshot().Tasks[0].Back != nil {
		t.Errorf("PF6: %q", l.message)
	}
}

// TestTemporaryLists checks making lists temporary, on both screens.
func TestTemporaryLists(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	lists, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	p := tasklistsState{original: lists, edited: slices.Clone(lists)}
	p.build(24, 80, now)
	p.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistTempField(0): "t"}}, store, 1, noLog)
	if got, err := store.Lists(1); err != nil || !got[0].Temporary || !got[0].Shown {
		t.Errorf("saved %+v, %v, %q", got, err, p.message)
	}
	s, _, _ := p.build(24, 80, now)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "X            T Inbox") {
		t.Errorf("tasklists:\n%s", text)
	}

	rig := newReturnsRig(t)
	if err := rig.cfg.Users.SetSite(&users.Site{BaseURL: "https://adhd.example.com/"}); err != nil {
		t.Fatal(err)
	}
	tr, why := startTrello(rig.cfg.Users, rig.user.ID, true, rig.cfg.TrelloBaseURL)
	if why != "" {
		t.Fatal(why)
	}
	r := &trelloRig{t: t, store: rig.cfg.Users, tr: tr}
	r.draw()
	if !strings.Contains(r.text(), "T Work / Today") {
		t.Errorf("Trello lists:\n%s", r.text())
	}
	ideas := r.index("l-ideas")
	r.key(go3270.AIDEnter, map[string]string{tSelField + ideas: "", tTempField + ideas: "T"})
	if !r.tr.isError || !strings.Contains(r.tr.message, "needs an X too: Someday / Ideas") {
		t.Errorf("temporary but not chosen: %q", r.tr.message)
	}
	r.key(go3270.AIDEnter, map[string]string{tSelField + ideas: "X"})
	saved := map[string]bool{}
	dests, err := rig.cfg.tasksFor(&rig.user).Destinations()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dests {
		saved[d.ListID] = d.Temporary
	}
	if !saved["l-ideas"] || !saved["l-today"] || r.tr.isError {
		t.Errorf("saved %v, %q", saved, r.tr.message)
	}
}

// TestReturnMovedAtTrello checks that cards moved at Trello, not here, go
// back too: found at the next look, or for one moved just before midnight,
// the first after it.
func TestReturnMovedAtTrello(t *testing.T) {
	ctx := context.Background()
	rig := newReturnsRig(t)
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 29, 9, 0, 0, 0, denver)
	rig.fake.Now = func() time.Time { return clock }
	u := rig.cfg.ownTasks(&rig.user).(userTasks)
	u.now = func() time.Time { return clock }
	trello := rig.cfg.tasksFor(&rig.user)
	r := newReturnRunner(rig.cfg, noLog)
	look := func(day, hour, minute int) {
		clock = time.Date(2026, 12, day, hour, minute, 0, 0, denver)
		r.run(ctx, clock)
	}
	today := tasks.Destination{BoardID: "b-work", Board: "Work", ListID: "l-today", List: "Today"}
	week := tasks.Destination{BoardID: "b-work", Board: "Work", ListID: "l-week", List: "This week"}
	errands := tasks.Destination{BoardID: "b-home", Board: "Home", ListID: "l-errands", List: "Errands"}
	on := func(d tasks.Destination) []tasks.Task {
		t.Helper()
		cards, err := trello.Cards(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	has := func(d tasks.Destination, c tasks.Task) bool {
		return slices.ContainsFunc(on(d), func(x tasks.Task) bool { return x.CardID == c.CardID })
	}
	// atTrello moves c without this server's knowing, as the web site does.
	atTrello := func(c tasks.Task, d tasks.Destination) {
		t.Helper()
		if err := trello.Move(ctx, c, d); err != nil {
			t.Fatal(err)
		}
	}
	back := func() map[string]string {
		t.Helper()
		kept, err := rig.cfg.Returns.List(u.owner)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, k := range kept {
			out[k.CardID] = k.To.List + " " + k.Day
		}
		return out
	}

	there, moved, stays, late, early := on(today)[0], on(errands)[0], on(errands)[1], on(week)[0], on(week)[1]
	look(29, 9, 0)
	if got := back(); len(got) != 0 {
		t.Fatalf("on the list already, to go back: %v", got)
	}
	atTrello(moved, today) // from another board
	atTrello(stays, today)
	look(29, 9, 1)
	if got := back(); len(got) != 0 {
		t.Errorf("looked again too soon: %v", got)
	}
	look(29, 9, 5)
	if got := back(); len(got) != 2 || got[moved.CardID] != "Errands 2026-12-30" {
		t.Errorf("found %v", got)
	}

	// PF6 lasts: it is not found again.
	stays.Dest = today
	if err := u.CancelReturn(stays); err != nil {
		t.Fatal(err)
	}
	look(29, 9, 10)
	if got := back(); len(got) != 1 {
		t.Errorf("after PF6: %v", got)
	}

	// One moved just before midnight goes back at it; one just after, not
	// until the next.
	look(29, 23, 58)
	clock = time.Date(2026, 12, 29, 23, 59, 30, 0, denver)
	atTrello(late, today)
	clock = time.Date(2026, 12, 30, 0, 0, 10, 0, denver)
	atTrello(early, today)
	look(30, 0, 1)
	if !has(errands, moved) || !has(week, late) || !has(today, stays) || !has(today, there) || !has(today, early) {
		t.Error("the wrong cards went back at midnight")
	}
	if got := back(); len(got) != 1 || got[early.CardID] != "This week 2026-12-31" {
		t.Errorf("left to go back: %v", got)
	}

	// With no temporary list left, nothing seen is kept to act on later.
	if err := rig.cfg.Users.Update(func(list *[]users.User, _ func() int) error {
		for i := range *list {
			if l := (*list)[i].Trello; l != nil {
				for j := range l.Lists {
					l.Lists[j].Temporary = false
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	look(30, 9, 0)
	if _, ok, err := rig.cfg.Returns.Home(u.owner, moved.CardID); ok || err != nil {
		t.Errorf("still knows where a card was: %v, %v", ok, err)
	}
}
