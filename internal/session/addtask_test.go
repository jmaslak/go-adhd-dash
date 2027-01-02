// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// fakeAdder offers dests and records what it is asked to add, failing with
// err when set.
type fakeAdder struct {
	dests   []tasks.Destination
	destErr error
	err     error
	added   []string
	due     time.Time // of the last added
}

func (f *fakeAdder) Destinations() ([]tasks.Destination, error) { return f.dests, f.destErr }

func (f *fakeAdder) Add(title string, due time.Time, d tasks.Destination) error {
	if f.err != nil {
		return f.err
	}
	f.due = due
	f.added = append(f.added, title+" -> "+d.List)
	return nil
}

var twoDests = []tasks.Destination{{List: "Inbox", Tag: "home"}, {List: "To Do", Tag: "work"}}

func TestAddTaskScreen(t *testing.T) {
	var a addTaskState
	s, row, col := buildAddTask(24, 80, now, &fakeAdder{dests: twoDests}, &a)
	rows := screenText(t, s, 24, 80)
	text := strings.Join(rows, "\n")
	for _, want := range []string{"Title ===>", "  1 Inbox [home]", "  2 To Do [work]", "List  ===>", "PF3=Cancel Enter=Add"} {
		if !strings.Contains(text, want) {
			t.Errorf("screen lacks %q:\n%s", want, text)
		}
	}
	if !strings.HasPrefix(rows[atTitleRow], " Title ===>") || !strings.HasPrefix(rows[atListRow], " List  ===>") || !strings.HasPrefix(rows[atListsRow], " No.") {
		t.Errorf("want the title, then the list's number, then the lists:\n%s", text)
	}
	if row != atTitleRow || col != len(atTitleLabel)+2 {
		t.Errorf("cursor at %d,%d, want the title", row, col)
	}

	// One list is picked already.
	s, _, _ = buildAddTask(24, 80, now, &fakeAdder{dests: twoDests[:1]}, &a)
	for _, f := range s {
		if f.Name == atListField && f.Content != "1" {
			t.Errorf("sole list not picked: %+v", f)
		}
	}

	for _, c := range []struct {
		adder TaskAdder
		want  string
	}{
		{&fakeAdder{}, "No lists are shown on MY TASKS"},
		{&fakeAdder{destErr: errors.New("could not read your tasklists: bad")}, "could not read your tasklists: bad"},
		{nil, "not available"},
	} {
		s, _, _ = buildAddTask(24, 80, now, c.adder, &addTaskState{})
		if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, c.want) {
			t.Errorf("screen lacks %q:\n%s", c.want, text)
		}
	}

	// More lists than fit.
	var many []tasks.Destination
	for i := range 30 {
		many = append(many, tasks.Destination{List: fmt.Sprint("l", i), Tag: "t"})
	}
	s, _, _ = buildAddTask(24, 80, now, &fakeAdder{dests: many}, &addTaskState{})
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "... and 18 more, 13 to 30") {
		t.Errorf("lists that do not fit not summarized:\n%s", text)
	}
}

func TestAddTaskHandle(t *testing.T) {
	enter := func(title, list string) go3270.Response {
		return go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{atTitleField: title, atListField: list}}
	}
	adder := &fakeAdder{dests: twoDests}
	var a addTaskState
	buildAddTask(24, 80, now, adder, &a)

	for _, c := range []struct {
		title, list, want string
		onList            bool
	}{
		{"  ", "1", "Type the task's title.", false},
		{"x", "", "Type a list's number, 1 to 2.", true},
		{"x", "3", "Type a list's number, 1 to 2.", true},
		{"x", "z", "Type a list's number, 1 to 2.", true},
	} {
		if leave, added := a.handle(enter(c.title, c.list), adder, time.UTC); leave || added != "" || a.message != c.want || a.cursorOnList != c.onList || !a.isError {
			t.Errorf("%q %q: leave %v, added %q, message %q, on list %v", c.title, c.list, leave, added, a.message, a.cursorOnList)
		}
		if a.title != c.title || a.list != c.list {
			t.Errorf("%q %q: typed kept as %q %q", c.title, c.list, a.title, a.list)
		}
	}

	adder.err = errors.New("tasklist changed")
	if leave, _ := a.handle(enter("x", "2"), adder, time.UTC); leave || !strings.Contains(a.message, "Could not add: tasklist changed") {
		t.Errorf("failed add: leave %v, message %q", leave, a.message)
	}

	adder.err = nil
	leave, added := a.handle(enter(" write report ", " 2"), adder, time.UTC)
	if !leave || added != `Added "write report" to To Do.` || fmt.Sprint(adder.added) != "[write report -> To Do]" {
		t.Errorf("add: leave %v, added %q, adder got %v", leave, added, adder.added)
	}

	if leave, _ := a.handle(go3270.Response{AID: go3270.AIDPF3}, adder, time.UTC); !leave {
		t.Error("PF3 does not leave")
	}
}
