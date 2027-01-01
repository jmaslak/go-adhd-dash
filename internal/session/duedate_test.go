// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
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
		due, err := parseDue(typed, time.Time{}, dueZone)
		if err != nil {
			t.Fatal(err)
		}
		// As Trello gives it back, in UTC.
		if got := taskDueText(due.UTC(), dueNow); got != want {
			t.Errorf("%s: %q; want %q", typed, got, want)
		}
		if got := dueField(due.UTC(), dueZone); got != typed {
			t.Errorf("%s is shown as %s", typed, got)
		}
		if late := overdue(tasks.Task{Due: due}, dueNow); late != (typed < "2026-12-29") {
			t.Errorf("%s: overdue %v", typed, late)
		}
	}
	if got := taskDueText(time.Date(2026, 12, 29, 17, 0, 0, 0, dueZone), dueNow); got != "due today 17:00" {
		t.Errorf("with a time: %q", got)
	}
	// A card's own time of day is kept; blank is none; the rest are refused.
	due, err := parseDue(" 2027-01-05 ", time.Date(2026, 12, 29, 9, 30, 0, 0, dueZone), dueZone)
	if err != nil || !due.Equal(time.Date(2027, 1, 5, 9, 30, 0, 0, dueZone)) {
		t.Errorf("moved to %v, %v", due, err)
	}
	if due, err := parseDue("  ", dueNow, dueZone); err != nil || !due.IsZero() {
		t.Errorf("blank: %v, %v", due, err)
	}
	for _, bad := range []string{"tomorrow", "2026-02-30", "12/30/2026"} {
		if _, err := parseDue(bad, time.Time{}, dueZone); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

func TestAddTaskDue(t *testing.T) {
	adder := &fakeAdder{dests: twoDests}
	var a addTaskState
	enter := func(due string) bool {
		buildAddTask(24, 80, dueNow, adder, &a)
		leave, _ := a.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{atTitleField: "x", atDueField: due, atBoardField: "1"}}, adder, dueZone)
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

func TestTaskDetailsDue(t *testing.T) {
	src := &fakeTasks{details: tasks.Details{Title: "task 2", Due: time.Date(2026, 12, 30, 17, 0, 0, 0, dueZone)}}
	d := startDetails(src, tasks.Task{Number: 2, Title: "task 2", CardID: "102"})
	key := func(aid go3270.AID, title, due string) bool {
		buildTaskDetails(24, 80, dueNow, &d)
		return d.handle(go3270.Response{AID: aid, Values: map[string]string{detailsTitleField: title, detailsDueField: due}}, src, dueZone, noLog)
	}
	text := func() string {
		s, _, _ := buildTaskDetails(24, 80, dueNow, &d)
		return strings.Join(screenText(t, s, 24, 80), "\n")
	}

	if got := text(); !strings.Contains(got, "Due   ===> 2026-12-30 Wed Dec 30 17:00") {
		t.Errorf("shown as:\n%s", got)
	}
	if key(go3270.AIDEnter, "task 2", "2026-12-30") || len(src.dues) != 0 || d.isError {
		t.Errorf("unchanged: %v, %q", src.dues, d.message)
	}
	// A bad date changes nothing, the title typed with it neither.
	if key(go3270.AIDEnter, "new", "x"); !d.isError || len(src.renamed) != 0 || len(src.dues) != 0 {
		t.Errorf("a bad date: renamed %v, due %v, %q", src.renamed, src.dues, d.message)
	}
	if _, row, _ := buildTaskDetails(24, 80, dueNow, &d); row != detailsFirstRow+dueLine(1) {
		t.Errorf("cursor on row %d, not the due date", row)
	}
	// PF3 warns of a date not saved.
	if key(go3270.AIDPF3, "task 2", "2027-01-05") || !strings.Contains(d.message, "Not saved") {
		t.Errorf("PF3: %q", d.message)
	}
	// Both at once; the card keeps its time of day, 17:00, midnight in UTC.
	key(go3270.AIDEnter, "new", "2027-01-05")
	if !slices.Equal(src.renamed, []string{"2>new"}) || !slices.Equal(src.dues, []string{"2>2027-01-06 00:00"}) || d.message != `Renamed to "new". Due 2027-01-05.` {
		t.Errorf("renamed %v, due %v, %q", src.renamed, src.dues, d.message)
	}
	key(go3270.AIDEnter, "new", "")
	if len(src.dues) != 2 || !d.details.Due.IsZero() || d.message != "Removed the due date." || !strings.Contains(text(), dueHint) {
		t.Errorf("removed: %v, %q", src.dues, d.message)
	}
	// One that fails is kept typed.
	src.failOn = 2
	if key(go3270.AIDEnter, "new", "2027-01-09"); !d.isError || d.typedDue == nil || !strings.Contains(text(), "2027-01-09") {
		t.Errorf("failed: %q", d.message)
	}
	// With the details unread, the due date is not known, nor asked for.
	src.boardsErr = errors.New("401 Unauthorized")
	d = startDetails(src, tasks.Task{Title: "task 2"})
	if got := text(); strings.Contains(got, "Due") {
		t.Errorf("unread:\n%s", got)
	}
}

// TestTasklistDue checks a tasklist's task's due date from typing it to the
// task screen and dashboard.
func TestTasklistDue(t *testing.T) {
	ctx := context.Background()
	store := &tasklist.Store{Dir: t.TempDir()}
	card := tasks.Task{Title: "Card", CardID: "c1", Tags: []string{"work"}, Due: time.Date(2026, 12, 30, 17, 0, 0, 0, dueZone)}
	remote := &fakeTasks{snap: tasks.Snapshot{Tasks: []tasks.Task{card}, Fetched: dueNow}}
	u := userTasks{owner: 1, tasklists: store, trello: remote, now: func() time.Time { return dueNow }}
	inbox := tasklistDest(tasklist.List{Name: "Inbox"})
	due := time.Date(2026, 12, 28, 23, 59, 0, 0, dueZone)
	if _, err := u.Add(ctx, "Call", due, inbox); err != nil {
		t.Fatal(err)
	}

	snap := u.Snapshot()
	if got := fmt.Sprint(taskPrefix(snap.Tasks[0]), taskPrefix(snap.Tasks[1])); got != "[work] [due Wed 17:00] [due Mon]" && got != "[work] [due Wed 17:00][due Mon]" {
		t.Errorf("tags %s", got)
	}
	if len(remote.snap.Tasks[0].Tags) != 1 {
		t.Errorf("the cached card's tags were changed: %v", remote.snap.Tasks[0].Tags)
	}
	s, _, _, _, _ := buildTaskList(24, 80, dueNow, snap, &taskPageState{})
	for _, f := range s {
		if f.Content == "Call" && f.Color != go3270.Red || f.Content == "Card" && f.Color == go3270.Red {
			t.Errorf("wrong color: %+v", f)
		}
	}
	plain, err := withEntries(store, 1, []tasks.Task{card}, dueZone)
	if err != nil {
		t.Fatal(err)
	}
	entries, open := taskEntries(view{Now: dueNow, Tasks: plain})
	if l := entries[1].line; open != 2 || l[len(l)-1].Content != "(due Mon)" || l[len(l)-1].Color != go3270.Red || l[len(l)-2].Color != go3270.Red {
		t.Errorf("dashboard: %d open, %+v", open, l)
	}

	// Edited on its screen: a bad date is refused, one left alone is kept.
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	l := startEntry(*snap.Tasks[1].Entry)
	if l.save(map[string]string{teDueField: "x"}, store, 1, logf) || !l.cursorOnDue {
		t.Errorf("took a bad date: %q", l.message)
	}
	if _, row, _ := buildEntry(24, 80, dueNow, &l); row != teDueRow {
		t.Errorf("cursor on row %d", row)
	}
	if !l.save(map[string]string{teDueField: "2027-01-05"}, store, 1, logf) {
		t.Fatal(l.message)
	}
	if got := u.Snapshot().Tasks[1]; got.Entry.Due != "2027-01-05" || got.Entry.Title != "Call" {
		t.Errorf("saved %+v", got.Entry)
	}
	if err := u.SetDue(ctx, u.Snapshot().Tasks[1], time.Time{}); err != nil || !u.Snapshot().Tasks[1].Due.IsZero() {
		t.Errorf("not removed: %v", err)
	}
	if want := []string{`set the due date of task "Call" to 2027-01-05`}; !slices.Equal(logged, want) {
		t.Errorf("logged %q; want %q", logged, want)
	}
}
