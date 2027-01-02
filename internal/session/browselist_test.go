// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// ideas are n tasks on Someday.
func ideas(n int) []tasks.Task {
	var out []tasks.Task
	for i := range n {
		out = append(out, tasks.Task{Number: i + 1, Title: fmt.Sprint("idea ", i+1), ID: fmt.Sprint("c", i), Dest: someday})
	}
	return out
}

func TestTaskListBrowse(t *testing.T) {
	tp := &taskPageState{}
	all := someTasks(3)
	if a := tp.handleList(go3270.Response{AID: go3270.AIDPF9, Values: map[string]string{"mark:101": "X"}}, all, 1, &fakeTasks{}, noLog); a != taskListBrowse || !tp.marked["101"] {
		t.Errorf("PF9: %v, marks %v; want the lists, the mark kept", a, tp.marked)
	}
	if a := tp.handleList(go3270.Response{AID: go3270.AIDPF9}, all, 1, nil, noLog); a != taskListStay || !strings.Contains(tp.message, "not available") {
		t.Errorf("PF9 with no tasks: %v, %q", a, tp.message)
	}
	s, _, _, _, _ := buildTaskList(24, 80, now, tasks.Snapshot{Tasks: all}, &taskPageState{})
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "PF9=Lists") || !strings.Contains(text, "PF10/11=Reorder") || !strings.Contains(text, "PF2=Recur") {
		t.Errorf("task list does not offer other lists, reordering and recurring tasks:\n%s", text)
	}
}

func TestBrowsePicker(t *testing.T) {
	b := startBrowse(&fakeTasks{})
	s, crow, _ := buildBrowse(24, 80, now, &b)
	text := strings.Join(screenText(t, s, 24, 80), "\n")
	for _, want := range []string{"LISTS", "Show which list?", "Today [work]", "Someday", "Enter=Show the list selected"} {
		if !strings.Contains(text, want) {
			t.Errorf("lists lack %q:\n%s", want, text)
		}
	}
	if crow != taskFirstRow {
		t.Errorf("cursor on row %d; want the first list", crow)
	}
	if back, _, ok := b.handle(go3270.Response{AID: go3270.AIDEnter}); back || ok || !b.isError {
		t.Errorf("Enter with nothing selected: back %v, ok %v, %q", back, ok, b.message)
	}
	if back, d, ok := b.handle(go3270.Response{AID: go3270.AIDEnter, Values: map[string]string{"dest:Someday": "S"}}); back || !ok || d != someday {
		t.Errorf("Enter with Someday selected: back %v, %v, %+v", back, ok, d)
	}
	if back, _, _ := b.handle(go3270.Response{AID: go3270.AIDPF3}); !back {
		t.Errorf("PF3 did not go back")
	}
}

func TestListView(t *testing.T) {
	backend := &fakeTasks{onList: map[string][]tasks.Task{"Someday": ideas(25)}}
	v := &listView{backend, someday}
	if s := v.Snapshot(); len(s.Tasks) != 25 || s.Err != nil {
		t.Errorf("snapshot: %d tasks, %v", len(s.Tasks), s.Err)
	}
	backend.listsErr = errors.New("bad")
	if s := v.Snapshot(); s.Err == nil {
		t.Error("a failed read does not say so")
	}
	backend.listsErr = nil

	// Adding offers this list only.
	if ds, _ := v.Destinations(); len(ds) != 1 || ds[0] != someday {
		t.Errorf("add destinations %+v", ds)
	}
	// Moving offers them all.
	if ds, _ := v.Lists(); len(ds) != 3 {
		t.Errorf("lists %+v", ds)
	}
}

func TestTaskScreenOfAList(t *testing.T) {
	backend := &fakeTasks{onList: map[string][]tasks.Task{"Someday": ideas(25)}}
	tp := &taskPageState{view: &listView{backend, someday}}
	if tp.source(backend) != TaskSource(tp.view) {
		t.Errorf("a list's screen does not change the list")
	}
	if tp.adder(backend) != TaskAdder(tp.view) {
		t.Errorf("a list's screen does not add to the list")
	}
	if main := (&taskPageState{}); main.source(backend) != TaskSource(backend) || main.source(nil) != nil || main.adder(nil) != nil {
		t.Errorf("the user's tasks' screen does not change the user's tasks")
	}

	s, _, total, _, _ := buildTaskList(24, 80, now, tp.view.Snapshot(), tp)
	rows := screenText(t, s, 24, 80)
	text := strings.Join(rows, "\n")
	for _, want := range []string{"TASKLIST", "Someday 25 open, page 1/2 (not on your task list)", "   idea 1", "PF5 moves them, PF6 completes", "PF7=Up PF8=Dn"} {
		if !strings.Contains(text, want) {
			t.Errorf("list's task screen lacks %q:\n%s", want, text)
		}
	}
	if total != 2 {
		t.Errorf("%d pages, want 2", total)
	}

	// The same keys as the user's tasks: here, marking two and archiving
	// them.
	all := tp.view.Snapshot().Tasks
	if a := tp.handleList(go3270.Response{AID: go3270.AIDPF6, Values: map[string]string{"mark:c0": "X", "mark:c2": "X"}}, all, total, tp.source(backend), noLog); a != taskListConfirm {
		t.Fatalf("PF6: %v, %q", a, tp.message)
	}
	tp.handleConfirm(go3270.Response{AID: go3270.AIDPF4}, tp.source(backend), noLog)
	if fmt.Sprint(backend.archived) != "[1 3]" || tp.message != "Completed 2 tasks." {
		t.Errorf("archived %v: %q", backend.archived, tp.message)
	}

	// A list on the task list says so.
	tp = &taskPageState{view: &listView{backend, today}}
	s, _, _, _, _ = buildTaskList(24, 80, now, tp.view.Snapshot(), tp)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "Today 0 open (your tasks tagged [work])") {
		t.Errorf("Today:\n%s", text)
	}
}
