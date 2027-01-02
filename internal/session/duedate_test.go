// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// dueNow is a Tuesday afternoon, west of UTC, where the UTC day ends early.
var (
	dueZone = time.FixedZone("MST", -7*3600)
	dueNow  = time.Date(2026, 12, 29, 15, 0, 0, 0, dueZone)
)

func TestTaskDueText(t *testing.T) {
	for typed, want := range map[string]string{
		"2026-12-29": "due today", "2026-12-30": "due Wed", "2026-12-28": "due Mon",
		"2026-12-01": "due Dec 1", "2027-01-20": "due Jan 20 2027",
	} {
		due, err := parseDue(typed, dueZone)
		if err != nil {
			t.Fatal(err)
		}
		if got := taskDueText(due, dueNow); got != want {
			t.Errorf("%s: %q; want %q", typed, got, want)
		}
		if got := dueField(due); got != typed {
			t.Errorf("%s is shown as %s", typed, got)
		}
		if late := overdue(tasks.Task{Due: due}, dueNow); late != (typed < "2026-12-29") {
			t.Errorf("%s: overdue %v", typed, late)
		}
	}
	// Blank is none; the rest are refused.
	if due, err := parseDue("  ", dueZone); err != nil || !due.IsZero() {
		t.Errorf("blank: %v, %v", due, err)
	}
	for _, bad := range []string{"tomorrow", "2026-02-30", "12/30/2026"} {
		if _, err := parseDue(bad, dueZone); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

func TestAddTaskDue(t *testing.T) {
	adder := &fakeAdder{dests: twoDests}
	var a addTaskState
	enter := func(due string) bool {
		buildAddTask(24, 80, dueNow, adder, &a)
		leave, _ := a.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{atTitleField: "x", atDueField: due, atListField: "1"}}, adder, dueZone)
		return leave
	}
	if enter("soon") || !strings.Contains(a.message, `"soon" is not a date, yyyy-mm-dd`) || len(adder.added) != 0 {
		t.Errorf("a bad date: %q, added %v", a.message, adder.added)
	}
	s, row, _ := buildAddTask(24, 80, dueNow, adder, &a)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); row != atDueRow || !strings.Contains(text, "Due   ===> soon") {
		t.Errorf("cursor on row %d:\n%s", row, text)
	}
	if !enter("2026-12-30") || !adder.due.Equal(time.Date(2026, 12, 30, 23, 59, 0, 0, dueZone)) {
		t.Errorf("added due %v, %q", adder.due, a.message)
	}
	if !enter("") || !adder.due.IsZero() {
		t.Errorf("added with none, due %v", adder.due)
	}
}

// TestTasklistDue checks a tasklist's task's due date from typing it to the
// task screen and dashboard.
func TestTasklistDue(t *testing.T) {
	store := &tasklist.Store{Dir: t.TempDir()}
	u := userTasks{owner: 1, tasklists: store, now: func() time.Time { return dueNow }}
	inbox := tasklistDest(tasklist.List{Name: "Inbox"})
	due := time.Date(2026, 12, 28, 23, 59, 0, 0, dueZone)
	if err := u.Add("Call", due, inbox); err != nil {
		t.Fatal(err)
	}

	snap := u.Snapshot()
	if got := taskPrefix(snap.Tasks[0]); got != "[due Mon]" {
		t.Errorf("tags %s", got)
	}
	s, _, _, _, _ := buildTaskList(24, 80, dueNow, snap, &taskPageState{})
	for _, f := range s {
		if f.Content == "Call" && f.Color != go3270.Red {
			t.Errorf("wrong color: %+v", f)
		}
	}
	plain, err := withEntries(store, 1, dueZone)
	if err != nil {
		t.Fatal(err)
	}
	entries, open := taskEntries(view{Now: dueNow, Tasks: plain})
	if l := entries[0].line; open != 1 || l[len(l)-1].Content != "(due Mon)" || l[len(l)-1].Color != go3270.Red || l[len(l)-2].Color != go3270.Red {
		t.Errorf("dashboard: %d open, %+v", open, l)
	}

	// Edited on its screen: a bad date is refused, one left alone is kept.
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	l := startEntry(*snap.Tasks[0].Entry)
	if l.save(map[string]string{teDueField: "x"}, store, 1, logf) || !l.cursorOnDue {
		t.Errorf("took a bad date: %q", l.message)
	}
	if _, row, _ := buildEntry(24, 80, dueNow, &l); row != teDueRow {
		t.Errorf("cursor on row %d", row)
	}
	if !l.save(map[string]string{teDueField: "2027-01-05"}, store, 1, logf) {
		t.Fatal(l.message)
	}
	if got := u.Snapshot().Tasks[0]; got.Entry.Due != "2027-01-05" || got.Entry.Title != "Call" {
		t.Errorf("saved %+v", got.Entry)
	}
	l = startEntry(*u.Snapshot().Tasks[0].Entry)
	if !l.save(map[string]string{teDueField: ""}, store, 1, logf) || !u.Snapshot().Tasks[0].Due.IsZero() {
		t.Errorf("not removed: %q", l.message)
	}
	if want := []string{`set the due date of task "Call" to 2027-01-05`, `removed the due date of task "Call"`}; !slices.Equal(logged, want) {
		t.Errorf("logged %q; want %q", logged, want)
	}
}
