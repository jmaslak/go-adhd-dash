// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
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

// TestRunReturns moves a task until midnight, and checks that it goes back
// then where the user is, not where the server is, and that one that could
// not be moved is tried again.
func TestRunReturns(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	store := users.NewStore(filepath.Join(t.TempDir(), "users.json"))
	if _, _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(list *[]users.User, _ func() int) error {
		(*list)[0].Preferences.TimeZone = "America/Denver"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := Config{Users: store, Tasklists: &tasklist.Store{Dir: dir}}
	afternoon := time.Date(2026, 12, 29, 15, 0, 0, 0, denver)
	u := userTasks{owner: 1, tasklists: cfg.Tasklists, now: func() time.Time { return afternoon }}

	was, err := cfg.Tasklists.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Tasklists.SetLists(1, was, append(slices.Clone(was), tasklist.List{Name: "Tonight", Shown: true, Temporary: true})); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Tasklists.Save(1, tasklist.Entry{Title: "Call"}); err != nil {
		t.Fatal(err)
	}
	if err := u.Move(u.Snapshot().Tasks[0], tasks.Destination{List: "Tonight"}); err != nil {
		t.Fatal(err)
	}
	check := func(when, want string) {
		t.Helper()
		if got := u.Snapshot().Tasks[0].Dest.List; got != want {
			t.Errorf("%s: the task is on %s; want %s", when, got, want)
		}
	}

	var logged []string
	r := newReturnRunner(cfg, func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) })
	midnight := time.Date(2026, 12, 30, 0, 0, 0, 0, denver)
	// Midnight UTC has been and gone by then.
	r.run(midnight.Add(-time.Minute).UTC())
	check("before midnight", "Tonight")

	// With the file unreadable for a while, it fails once, and is not tried
	// again at every look.
	path := filepath.Join(dir, "1.json")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(midnight.UTC())
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	r.run(midnight.Add(time.Minute).UTC())
	check("too soon to try again", "Tonight")
	if len(logged) != 1 || !strings.Contains(logged[0], "moving tasks back") {
		t.Errorf("logged %q", logged)
	}
	r.run(midnight.Add(returnsRetry).UTC())
	check("tried again", "Inbox")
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
	m.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{"dest:Tonight": "S"}}, u, tp, noLog)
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
	s, _, _ = buildEntry(24, 80, dueNow, &l)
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
	p := startTasklists(lists)
	p.build(24, 80, now)
	p.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{tasklistTempField(0): "t"}}, store, 1, noLog)
	if got, err := store.Lists(1); err != nil || !got[0].Temporary || !got[0].Shown {
		t.Errorf("saved %+v, %v, %q", got, err, p.message)
	}
	s, _, _ := p.build(24, 80, now)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "X            T Inbox") {
		t.Errorf("tasklists:\n%s", text)
	}
}
