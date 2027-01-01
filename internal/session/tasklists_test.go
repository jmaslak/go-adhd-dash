// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

func TestTasklistTask(t *testing.T) {
	cfg := Config{Tasklists: &tasklist.Store{Dir: t.TempDir()}}
	now := time.Now()
	src := cfg.ownTasks(&users.User{ID: 1})
	var l entryState
	if l.save(map[string]string{"title": " "}, cfg.Tasklists, 1, noLog) {
		t.Fatal("accepted a blank title")
	}
	if !l.save(map[string]string{"title": "Visit"}, cfg.Tasklists, 1, noLog) {
		t.Fatal(l.message)
	}
	snap := src.Snapshot()
	if len(snap.Tasks) != 1 || snap.Tasks[0].Title != "Visit" {
		t.Fatal(snap)
	}
	task := snap.Tasks[0]
	edit := startEntry(*task.Entry)
	if !edit.save(map[string]string{"title": "Dentist"}, cfg.Tasklists, 1, noLog) {
		t.Fatal(edit.message)
	}
	v := gather(cfg, now, nil, nil, 1, nil)
	if len(v.Tasks) != 1 || v.Tasks[0].Title != "Dentist" {
		t.Fatal(v.Tasks)
	}
	if err := src.Archive(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	if len(src.Snapshot().Tasks) != 0 {
		t.Fatal("still listed")
	}
}

func TestTasklists(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	remote := &fakeTasks{}
	u := userTasks{owner: 1, tasklists: store, trello: remote, now: time.Now}
	tp := taskPageState{}
	if tp.handleList(go3270.Response{AID: go3270.AIDPF4}, nil, 1, u, noLog) != taskListAdd {
		t.Fatal("PF4 did not open Add")
	}
	names, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	page := startTasklists(names)
	screen, _, _ := page.build(24, 80, now)
	if !strings.Contains(strings.Join(screenText(t, screen, 24, 80), "\n"), "TASKLISTS") {
		t.Fatal("missing tasklists screen")
	}
	checkColor := func(screen go3270.Screen, i int, want go3270.Color) {
		t.Helper()
		for _, f := range screen {
			if f.Name == tasklistNameField(i) && f.Color == want {
				return
			}
		}
		t.Fatalf("tasklist row %d missing or wrong color", i)
	}
	checkColor(screen, 1, go3270.Red)
	if page.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistNameField(1): "Home"}}, store, 1, noLog) {
		t.Fatal(page.message)
	}
	screen, _, _ = page.build(24, 80, now)
	checkColor(screen, 0, go3270.Turquoise) // Home, now above Inbox
	checkColor(screen, 2, go3270.Red)
	// Home is offered for adding to only once it is shown.
	if ds, err := u.Destinations(); err != nil || slices.ContainsFunc(ds, func(d tasks.Destination) bool { return d.List == "Home" }) {
		t.Fatal(ds, err)
	}
	page.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistMarkField(0): "X"}}, store, 1, noLog)
	add := func(title, number string) {
		t.Helper()
		a := addTaskState{}
		screen, _, _ := buildAddTask(24, 80, now, u, &a)
		for _, f := range screen {
			if strings.HasPrefix(f.Name, "tl") {
				t.Fatal("tasklist editor on Add Task")
			}
		}
		text := strings.Join(screenText(t, screen, 24, 80), "\n")
		if !strings.Contains(text, " Inbox") || strings.Contains(text, "/ Inbox") || !strings.Contains(text, "Work / Today") {
			t.Fatal(text)
		}
		leave, _ := a.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{"title": title, "board": number}}, u, time.UTC)
		if !leave {
			t.Fatal(a.message)
		}
	}
	add("Card", "1")
	add("Call", "3")
	add("Shop", "3")
	add("Clean", "3")
	if !slices.Equal(remote.added, []string{"l1:Card"}) {
		t.Fatal(remote.added)
	}
	home := tasklistDest(tasklist.List{Name: "Home"})
	b := startBrowse(u)
	_, d, ok := b.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{listSelName(home): "X"}})
	if !ok || d != home {
		t.Fatal(d)
	}
	v := newListView(u, d)
	all := v.Snapshot().Tasks
	if len(all) != 3 || all[0].Title != "Call" {
		t.Fatal(all)
	}
	tp = taskPageState{view: v, marked: map[string]bool{all[0].CardID: true}}
	tp.reorder(go3270.Response{AID: go3270.AIDPF11}, all, v, noLog)
	all = v.Snapshot().Tasks
	if all[1].Title != "Call" {
		t.Fatal(all, tp.message)
	}
	if tp.handleList(go3270.Response{AID: go3270.AIDPF5}, all, 1, v, noLog) != taskListMove {
		t.Fatal(tp.message)
	}
	remote.boardsErr = errNoTrello
	m := startMove(v, tp.moving)
	if len(m.dests) != 2 || m.dests[1] != tasklistDest(tasklist.List{Name: "Inbox"}) {
		t.Fatal(m.dests)
	}
	if err := v.Move(t.Context(), all[1], m.dests[1]); err != nil {
		t.Fatal(err)
	}
	if len(v.Snapshot().Tasks) != 2 {
		t.Fatal("move failed")
	}
	if _, err := tp.adder(u).Add(t.Context(), "Read", time.Time{}, d); err != nil {
		t.Fatal(err)
	}
	if got := v.Snapshot().Tasks; len(got) != 3 || got[2].Title != "Read" {
		t.Fatal(got)
	}
}

func TestTasklistsPagingAndCancel(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	c := startTasklists([]tasklist.List{{Name: "Inbox", Shown: true}})
	draw := func() { s, _, _ := c.build(24, 80, now); screenText(t, s, 24, 80) }
	draw()
	c.handle(go3270.Response{AID: go3270.AIDPF8, Values: map[string]string{tasklistNameField(17): "Projects"}}, store, 1, noLog)
	draw()
	if c.start != 18 {
		t.Fatal(c.start)
	}
	c.handle(go3270.Response{AID: go3270.AIDPF7, Values: map[string]string{tasklistNameField(18): "Trips"}}, store, 1, noLog)
	draw()
	if c.handle(go3270.Response{AID: go3270.AIDEnter}, store, 1, noLog) {
		t.Fatal(c.message)
	}
	names, err := tasklistNames(store)
	if err != nil || !slices.Equal(names, []string{"Inbox", "Projects", "Trips"}) {
		t.Fatal(names, err)
	}
	draw()
	if c.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistNameField(2): "Travel"}}, store, 1, noLog) || c.isError {
		t.Fatal(c.message)
	}
	names[2] = "Travel"
	draw()
	// What was typed just before PF3 is warned of; another key between
	// warns again, and nothing is saved.
	discard := go3270.Response{AID: go3270.AIDPF3, Values: map[string]string{tasklistNameField(0): "Discard"}}
	if c.handle(discard, store, 1, noLog) || !c.isError || !strings.Contains(c.message, "Not saved") {
		t.Fatalf("left without warning: %q", c.message)
	}
	draw()
	if c.handle(go3270.Response{AID: go3270.AIDPF7}, store, 1, noLog) || c.handle(go3270.Response{AID: go3270.AIDPF3}, store, 1, noLog) {
		t.Fatal("left without warning again after another key")
	}
	draw()
	if !c.handle(go3270.Response{AID: go3270.AIDPF3}, store, 1, noLog) {
		t.Fatal("a second PF3 did not leave")
	}
	// With nothing changed, or changed back, it leaves at once.
	lists, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	c = startTasklists(lists)
	draw()
	c.handle(go3270.Response{AID: go3270.AIDPF8, Values: map[string]string{tasklistNameField(0): "Discard"}}, store, 1, noLog)
	if !c.handle(go3270.Response{AID: go3270.AIDPF3, Values: map[string]string{tasklistNameField(0): lists[0].Name}}, store, 1, noLog) {
		t.Fatalf("warned with nothing changed: %q", c.message)
	}
	if got, err := tasklistNames(store); err != nil || !slices.Equal(got, names) {
		t.Fatal(got, err)
	}
}

func TestTasklistSelection(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	cfg := Config{Tasklists: store}
	u := cfg.ownTasks(&users.User{ID: 1})
	if err := store.Save(1, tasklist.Entry{Title: "Call", List: "Inbox"}); err != nil {
		t.Fatal(err)
	}
	open := func() tasklistsState {
		rows, err := store.Lists(1)
		if err != nil {
			t.Fatal(err)
		}
		page := startTasklists(rows)
		screen, _, col := page.build(24, 80, now)
		if col != 1 || !strings.Contains(strings.Join(screenText(t, screen, 24, 80), "\n"), "Lists to show") {
			t.Fatal("missing list selector")
		}
		return page
	}
	save := func(page *tasklistsState, values map[string]string) {
		page.handle(go3270.Response{AID: go3270.AIDEnter, Values: values}, store, 1, noLog)
		if page.isError {
			t.Fatal(page.message)
		}
	}
	p := open()
	save(&p, map[string]string{tasklistMarkField(0): "", tasklistNameField(0): "Calls", tasklistNameField(1): "Home", tasklistMarkField(1): "X"})
	if err := store.Save(1, tasklist.Entry{Title: "Shop", List: "Home"}); err != nil {
		t.Fatal(err)
	}
	snap := u.Snapshot()
	if len(snap.Tasks) != 1 || snap.Tasks[0].Title != "Shop" || snap.Tasks[0].Number != 1 {
		t.Fatal(snap)
	}
	v := gather(cfg, now, nil, nil, 1, nil)
	if len(v.Tasks) != 1 || v.Tasks[0].Title != "Shop" {
		t.Fatal(v.Tasks)
	}
	cards, err := u.Cards(t.Context(), tasklistDest(tasklist.List{Name: "Calls"}))
	if err != nil || len(cards) != 1 || cards[0].Title != "Call" {
		t.Fatal(cards, err)
	}
	p = open()
	if p.original[0].Shown || !p.original[1].Shown {
		t.Fatal(p.original)
	}
	save(&p, map[string]string{tasklistMarkField(0): "X"})
	if len(u.Snapshot().Tasks) != 2 {
		t.Fatal("list did not reappear")
	}
}

// tasklistNames are the names of user 1's tasklists.
func tasklistNames(store *tasklist.Store) ([]string, error) {
	lists, err := store.Lists(1)
	var names []string
	for _, l := range lists {
		names = append(names, l.Name)
	}
	return names, err
}

func TestTasklistTags(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	u := Config{Tasklists: store}.ownTasks(&users.User{ID: 1})
	if err := store.Save(1, tasklist.Entry{Title: "Call"}); err != nil {
		t.Fatal(err)
	}
	lists, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	p := startTasklists(lists)
	draw := func() string {
		screen, _, _ := p.build(24, 80, now)
		return strings.Join(screenText(t, screen, 24, 80), "\n")
	}
	save := func(values map[string]string) {
		t.Helper()
		p.handle(go3270.Response{AID: go3270.AIDEnter, Values: values}, store, 1, noLog)
	}
	prefix := func() string {
		t.Helper()
		ts := u.Snapshot().Tasks
		if len(ts) != 1 {
			t.Fatal(ts)
		}
		return taskPrefix(ts[0])
	}
	if got := prefix(); got != "" {
		t.Errorf("untagged: %q", got)
	}

	draw()
	save(map[string]string{tasklistTagField(0): "a b"})
	if text := draw(); !p.isError || !strings.Contains(text, "cannot have a space") || !strings.Contains(text, "a b") {
		t.Errorf("a tag with a space: %s", text)
	}
	save(map[string]string{tasklistTagField(0): "in"})
	if text := draw(); p.isError || !strings.Contains(text, "X in           Inbox") {
		t.Errorf("tagged: %s", text)
	}
	if got := prefix(); got != "[in]" {
		t.Errorf("tagged: %q", got)
	}

	// Adding a task offers the list with its tag, unless it is hidden.
	dests, err := u.Destinations()
	if err != nil || len(dests) != 1 || dests[0].Tag != "in" {
		t.Fatal(dests, err)
	}
	save(map[string]string{tasklistMarkField(0): ""})
	if dests, err = u.Destinations(); err != nil || len(dests) != 0 {
		t.Fatal(dests, err)
	}
	a := addTaskState{}
	screen, _, _ := buildAddTask(24, 80, now, u, &a)
	if text := strings.Join(screenText(t, screen, 24, 80), "\n"); !strings.Contains(text, "No lists are shown on MY TASKS") {
		t.Errorf("adding with every list hidden: %s", text)
	}
}

// TestListsWithoutTrello checks that the tasklists are listed when Trello
// cannot be read, saying why its lists are missing, and with no error for a
// user without Trello.
func TestListsWithoutTrello(t *testing.T) {
	dir := t.TempDir()
	store := &tasklist.Store{Dir: dir}
	remote := &fakeTasks{}
	u := userTasks{owner: 1, tasklists: store, trello: remote, now: time.Now}
	browse := func(u userTasks) string {
		t.Helper()
		b := startBrowse(u)
		screen, _, _ := buildBrowse(24, 80, now, &b)
		return strings.Join(screenText(t, screen, 24, 80), "\n")
	}
	const failed = "Could not read your"

	if text := browse(u); strings.Contains(text, failed) || !strings.Contains(text, "Work / Today") || !strings.Contains(text, " Inbox") || strings.Contains(text, "/ Inbox") {
		t.Errorf("both read:\n%s", text)
	}
	remote.boardsErr = errors.New("401 Unauthorized")
	if text := browse(u); !strings.Contains(text, "Could not read your Trello boards: 401 Unauthorized") || !strings.Contains(text, " Inbox") || strings.Contains(text, "/ Inbox") {
		t.Errorf("Trello failing:\n%s", text)
	}
	alone := u
	alone.trello = nil
	if text := browse(alone); strings.Contains(text, failed) || !strings.Contains(text, " Inbox") || strings.Contains(text, "/ Inbox") {
		t.Errorf("no Trello linked:\n%s", text)
	}

	// The other way about, Trello's are listed.
	remote.boardsErr = nil
	if err := os.WriteFile(filepath.Join(dir, "1.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if text := browse(u); !strings.Contains(text, "Could not read your tasklists") || strings.Contains(text, "Trello boards") || !strings.Contains(text, "Work / Today") {
		t.Errorf("tasklists failing:\n%s", text)
	}
	a := addTaskState{}
	screen, _, _ := buildAddTask(24, 80, now, u, &a)
	if text := strings.Join(screenText(t, screen, 24, 80), "\n"); !strings.Contains(text, "could not read your tasklists") || !strings.Contains(text, "Work / Today") {
		t.Errorf("adding, with tasklists failing:\n%s", text)
	}
}

// TestTasklistLog checks that renaming a task and changing the tasklists
// are logged, and saving either unchanged is not.
func TestTasklistLog(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	if err := store.Save(1, tasklist.Entry{Title: "Call"}); err != nil {
		t.Fatal(err)
	}
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	_, entries, err := store.Load(1)
	if err != nil {
		t.Fatal(err)
	}
	l := startEntry(entries[0])
	if !l.save(nil, store, 1, logf) || len(logged) != 0 {
		t.Errorf("title unchanged: logged %q, %q", logged, l.message)
	}
	// A title refused is not taken for the one before.
	if l.save(map[string]string{"title": " "}, store, 1, logf) || !l.save(map[string]string{"title": "Shop"}, store, 1, logf) {
		t.Error(l.message)
	}

	lists, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	c := startTasklists(lists)
	for _, values := range []map[string]string{nil, {tasklistNameField(1): "Home"}, nil} {
		c.build(24, 80, now)
		c.handle(go3270.Response{AID: go3270.AIDEnter, Values: values}, store, 1, logf)
		if c.isError {
			t.Fatal(c.message)
		}
	}
	if want := []string{`renamed task "Call" to "Shop"`, "saved 2 tasklists, 1 shown"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q; want %q", logged, want)
	}
}

// TestDashboardTasklistsErr checks that tasklists that cannot be read are a
// row of their own on the dashboard, and not taken for a failure of Trello.
func TestDashboardTasklistsErr(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "1.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := gather(Config{Tasklists: &tasklist.Store{Dir: dir}}, now, nil, nil, 1, nil)
	if v.TasklistsErr == nil || v.TasksErr != nil {
		t.Fatalf("tasklists: %v, Trello: %v", v.TasklistsErr, v.TasksErr)
	}
	v.Tasks = someTasks(2)
	entries, open := taskEntries(v)
	if open != 2 || len(entries) != 3 {
		t.Fatalf("%d open, %d rows; want 2 and 3", open, len(entries))
	}
	l := entries[2].line
	if l[0].Content != "[tasklist]" || !strings.Contains(l[1].Content, "reading tasklists") || l[1].Color != go3270.Red {
		t.Errorf("row %+v", l)
	}
	if note, ok := tasksStatus(v.TasksErr, v.TasksFetched, v.TasksLoading); !ok || note.Content != "" {
		t.Errorf("heading says %q", note.Content)
	}
}

// TestMarkedKinds checks that the confirmation of completing tasks, and the
// refusal to move them, speak only of the kinds of task marked.
func TestMarkedKinds(t *testing.T) {
	card := tasks.Task{Title: "Card", CardID: "c1"}
	listed := tasks.Task{Title: "Call", CardID: tasklistCard + "1", Entry: &tasklist.Entry{ID: 1}}
	recurs := tasks.Task{Title: "Water plants", CardID: recurringCard + "1:2026-10-02:540"}
	const alone = "Recurring tasks cannot be moved; unmark them first."
	for _, c := range []struct {
		marked []tasks.Task
		note   string
		move   string // why PF5 will not move them; "" if it will
	}{
		{[]tasks.Task{card}, "Their Trello cards will be marked complete and taken off their lists.", ""},
		{[]tasks.Task{listed}, "They will be deleted from their tasklists.", ""},
		{[]tasks.Task{recurs}, "They will be marked complete now, and come due again as scheduled.", alone},
		{[]tasks.Task{card, listed}, "Trello cards will be taken off their lists; tasklist tasks are deleted.", ""},
		{[]tasks.Task{card, recurs}, "Trello cards will be taken off their lists; recurring tasks come due again.", alone},
		{[]tasks.Task{listed, recurs}, "Tasklist tasks are deleted; recurring tasks come due again.", alone},
		{[]tasks.Task{card, listed, recurs}, "Tasklist tasks are deleted, cards archived and recurring tasks rescheduled.", alone},
	} {
		tp := taskPageState{confirming: c.marked, marked: map[string]bool{}}
		screen := buildTaskConfirm(24, 80, now, &tp)
		if text := strings.Join(screenText(t, screen, 24, 80), "\n"); !strings.Contains(text, c.note) {
			t.Errorf("want %q:\n%s", c.note, text)
		}
		for _, m := range c.marked {
			tp.marked[m.CardID] = true
		}
		tp.handleList(go3270.Response{AID: go3270.AIDPF5}, c.marked, 1, &fakeTasks{}, noLog)
		if tp.message != c.move {
			t.Errorf("moving: %q; want %q", tp.message, c.move)
		}
	}
}

// TestTasklistsSorted checks that the screen lists the tasklists in
// alphabetical order, that each row still edits its own list, and that the
// order they are kept in stays as it was.
func TestTasklistsSorted(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	was, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetLists(1, was, []tasklist.List{{Name: "Work", Shown: true}, {Name: "errands"}, {Name: "Home", Tag: "h"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(1, tasklist.Entry{Title: "Shop", List: "errands"}); err != nil {
		t.Fatal(err)
	}
	lists, err := store.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	c := startTasklists(lists)
	names := func() string {
		c.build(24, 80, now)
		var out []string
		for _, l := range c.edited {
			if l.Name != "" {
				out = append(out, l.Name)
			}
		}
		return strings.Join(out, ",")
	}
	if got := names(); got != "errands,Home,Work" || c.unsaved() {
		t.Errorf("shown as %s, unsaved %v", got, c.unsaved())
	}
	// The first row, renamed past the others, and one added.
	c.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistNameField(0): "Zoo", tasklistNameField(3): "Books"}}, store, 1, noLog)
	if got := names(); got != "Books,Home,Work,Zoo" || c.isError || c.unsaved() {
		t.Errorf("after saving, shown as %s, %q", got, c.message)
	}
	kept, entries, err := store.Load(1)
	if err != nil || len(kept) != 4 || kept[0].Name != "Work" || kept[1].Name != "Zoo" || kept[2] != (tasklist.List{Name: "Home", Tag: "h"}) || kept[3].Name != "Books" || entries[0].List != "Zoo" {
		t.Errorf("kept %+v, %+v, %v", kept, entries, err)
	}
	// Saved again from the rows as they are now.
	c.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistNameField(0): ""}}, store, 1, noLog)
	if got := names(); got != "Home,Work,Zoo" || c.isError {
		t.Errorf("after removing one, shown as %s, %q", got, c.message)
	}
}
