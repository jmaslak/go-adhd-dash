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

// The lists of fakeMover: today's tasks are shown, and the others' not.
var (
	today   = tasks.Destination{List: "Today", Tag: "work", Shown: true}
	later   = tasks.Destination{List: "Later"}
	someday = tasks.Destination{List: "Someday"}
)

// errRefused is why the fakes fail to change a task.
var errRefused = errors.New("the disk is full")

// fakeMover has the lists above. It records what it moves where, failing for
// the task numbered failOn, and to give the lists with listsErr set.
type fakeMover struct {
	listsErr error
	failOn   int
	moved    []string // number>list
}

func (f *fakeMover) Lists() ([]tasks.Destination, error) {
	if f.listsErr != nil {
		return nil, f.listsErr
	}
	return []tasks.Destination{today, later, someday}, nil
}

func (f *fakeMover) Move(t tasks.Task, d tasks.Destination) error {
	if t.Number == f.failOn {
		return errRefused
	}
	f.moved = append(f.moved, fmt.Sprintf("%d>%s", t.Number, d.List))
	return nil
}

func TestTaskListMove(t *testing.T) {
	all := someTasks(5)
	tp := &taskPageState{}
	src := &fakeTasks{}
	if a := tp.handleList(go3270.Response{AID: go3270.AIDPF5}, all, 1, src, noLog); a != taskListStay || !strings.Contains(tp.message, "Nothing is marked") {
		t.Errorf("PF5 with nothing marked: %v, %q", a, tp.message)
	}
	if a := tp.handleList(go3270.Response{AID: go3270.AIDPF5, Values: map[string]string{"mark:102": "X"}}, all, 1, nil, noLog); a != taskListStay || !strings.Contains(tp.message, "not available") {
		t.Errorf("PF5 with no mover: %v, %q", a, tp.message)
	}
	a := tp.handleList(go3270.Response{AID: go3270.AIDPF5, Values: map[string]string{"mark:104": "x"}}, all, 1, src, noLog)
	if a != taskListMove || len(tp.moving) != 2 || tp.moving[0].Number != 2 || tp.moving[1].Number != 4 {
		t.Errorf("PF5 with marks: %v, moving %+v", a, tp.moving)
	}
	s, _, _, _, _ := buildTaskList(24, 80, now, tasks.Snapshot{Tasks: all}, &taskPageState{})
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "PF5 moves them") || strings.Contains(text, "PF5=Move") {
		t.Errorf("task list does not offer moving:\n%s", text)
	}
}

func TestMoveTask(t *testing.T) {
	all := someTasks(5)
	mover := &fakeMover{}
	tp := &taskPageState{marked: map[string]bool{"102": true, "104": true}}
	m := startMove(mover, []tasks.Task{all[1], all[3]})
	key := func(aid go3270.AID, values map[string]string) (bool, string, bool) {
		return m.handle(go3270.Response{AID: aid, Values: values}, mover, tp, noLog)
	}

	// Every list, the one shown with its tag.
	s, crow, ccol := buildMoveTask(24, 80, now, &m)
	text := strings.Join(screenText(t, s, 24, 80), "\n")
	for _, want := range []string{"Move 2 tasks to which list?", "Today [work]", "Later", "Someday"} {
		if !strings.Contains(text, want) {
			t.Errorf("lists screen lacks %q:\n%s", want, text)
		}
	}
	if crow != taskFirstRow || ccol != 1 {
		t.Errorf("cursor at %d,%d; want the first selection", crow, ccol)
	}

	// Enter with nothing, or two, selected stays.
	if back, _, _ := key(go3270.AIDEnter, nil); back || !m.isError || m.confirming {
		t.Errorf("Enter with nothing selected: back %v, message %q", back, m.message)
	}
	if back, _, _ := key(go3270.AIDEnter, map[string]string{"dest:Later": "S", "dest:Someday": "x"}); back || m.message != "Select only one list." {
		t.Errorf("two selected: back %v, message %q", back, m.message)
	}

	// One selected: the confirmation, which says its tasks will not be
	// shown; PF3 there goes back to the lists, still selected.
	key(go3270.AIDEnter, map[string]string{"dest:Later": "", "dest:Someday": "S"})
	if !m.confirming {
		t.Fatalf("Enter with one selected did not confirm: %q", m.message)
	}
	s, _, _ = buildMoveTask(24, 80, now, &m)
	text = strings.Join(screenText(t, s, 24, 80), "\n")
	for _, want := range []string{"Move 2 tasks to Someday?", "task 2", "task 4", "whose tasks are not shown here", "PF4=Move"} {
		if !strings.Contains(text, want) {
			t.Errorf("confirmation lacks %q:\n%s", want, text)
		}
	}
	if back, _, _ := key(go3270.AIDPF3, nil); back || m.confirming || m.picked != "Someday" {
		t.Errorf("PF3 on the confirmation: back %v, confirming %v, picked %q", back, m.confirming, m.picked)
	}
	if len(mover.moved) != 0 {
		t.Fatalf("moved before PF4: %v", mover.moved)
	}

	// PF4 moves them, and goes back with their marks gone.
	key(go3270.AIDEnter, nil)
	back, said, isError := key(go3270.AIDPF4, nil)
	if !back || isError || said != "Moved 2 tasks to Someday." {
		t.Errorf("PF4: back %v, %q, error %v", back, said, isError)
	}
	if fmt.Sprint(mover.moved) != "[2>Someday 4>Someday]" || len(tp.marked) != 0 {
		t.Errorf("moved %v, marks left %v", mover.moved, tp.marked)
	}

	// To a list shown, the confirmation names its tag.
	m = startMove(mover, []tasks.Task{all[0]})
	key(go3270.AIDEnter, map[string]string{"dest:Today": "S"})
	s, _, _ = buildMoveTask(24, 80, now, &m)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "Move 1 task to Today?") || !strings.Contains(text, "tagged [work]") {
		t.Errorf("confirmation to a list shown:\n%s", text)
	}

	// A failure stops there, keeping the mark of the one that failed.
	mover.failOn, mover.moved = 3, nil
	tp.marked = map[string]bool{"101": true, "103": true, "105": true}
	m = startMove(mover, []tasks.Task{all[0], all[2], all[4]})
	key(go3270.AIDEnter, map[string]string{"dest:Later": "S"})
	back, said, isError = key(go3270.AIDPF4, nil)
	if !back || !isError || !strings.Contains(said, `Moved 1 of 3. "task 3" was not moved`) || fmt.Sprint(mover.moved) != "[1>Later]" || !tp.marked["103"] || !tp.marked["105"] || tp.marked["101"] {
		t.Errorf("failing: back %v, %q, moved %v, marks %v", back, said, mover.moved, tp.marked)
	}

	// PF3 on the lists goes back, moving nothing.
	mover.moved = nil
	m = startMove(mover, []tasks.Task{all[0]})
	if back, said, _ := key(go3270.AIDPF3, map[string]string{"dest:Later": "S"}); !back || said != "" || len(mover.moved) != 0 {
		t.Errorf("PF3 on the lists: back %v, %q", back, said)
	}
}

func TestMoveTaskPagesAndErrors(t *testing.T) {
	// A selection on one page survives paging and is kept unless replaced.
	m := moveTaskState{moving: someTasks(1)}
	for i := range 30 {
		m.dests = append(m.dests, tasks.Destination{List: fmt.Sprint("list ", i)})
	}
	mover := &fakeMover{}
	tp := &taskPageState{}
	m.handle(go3270.Response{AID: go3270.AIDPF8, Values: map[string]string{"dest:list 3": "S"}}, mover, tp, noLog)
	s, _, _ := buildMoveTask(24, 80, now, &m)
	text := strings.Join(screenText(t, s, 24, 80), "\n")
	if m.page != 1 || m.picked != "list 3" || !strings.Contains(text, "page 2/2") || !strings.Contains(text, "list 29") {
		t.Errorf("after PF8: page %d, picked %q:\n%s", m.page, m.picked, text)
	}
	m.handle(go3270.Response{AID: go3270.AIDPF7, Values: map[string]string{"dest:list 20": ""}}, mover, tp, noLog)
	if m.page != 0 || m.picked != "list 3" {
		t.Errorf("after PF7: page %d, picked %q", m.page, m.picked)
	}
	s, _, _ = buildMoveTask(24, 80, now, &m)
	for _, f := range s {
		if f.Name == "dest:list 3" && f.Content != "S" {
			t.Errorf("the selection is not shown: %+v", f)
		}
	}

	// Lists that cannot be read say why.
	m = startMove(&fakeMover{listsErr: errors.New("could not read your tasklists: bad")}, someTasks(1))
	s, _, _ = buildMoveTask(24, 80, now, &m)
	if text := strings.Join(screenText(t, s, 24, 80), "\n"); !strings.Contains(text, "Could not read your tasklists: bad") {
		t.Errorf("no lists:\n%s", text)
	}
	if back, _, _ := m.handle(go3270.Response{AID: go3270.AIDEnter}, mover, tp, noLog); back || !m.isError {
		t.Errorf("Enter with no lists: back %v, message %q", back, m.message)
	}
}
