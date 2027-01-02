// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package tasks describes a user's open tasks as the screens show and change
// them, whichever store each is kept in: a tasklist's (see package tasklist)
// or a recurring one (see package recurring).
package tasks

import (
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
)

// Destination is a tasklist, as a place to show tasks from, add them to or
// move them to.
type Destination struct {
	List string // its name, which finds it

	// Tag is the tag its tasks are given; "" for none, or for a list whose
	// tasks are not shown.
	Tag string

	// Shown is whether its tasks are on the task screen and dashboard.
	Shown bool

	// Temporary is set for a list whose tasks moved to it go back at
	// midnight to where they were.
	Temporary bool
}

// Task is one open task.
type Task struct {
	// Entry is the tasklist entry the task is; nil for a recurring task.
	Entry *tasklist.Entry

	// ID is the task's own, among every kind of task its user has.
	ID string

	// Number is the task's place in the list of tasks, from 1. It changes
	// as tasks are added and archived; ID does not.
	Number int
	Title  string
	Tags   []string

	// Dest is the tasklist it is on; zero for a recurring task.
	Dest Destination

	// Due is when a task on a tasklist is due; zero for no due date.
	Due time.Time

	// Back is the list the task goes back to at midnight; nil for none.
	Back *Destination
}

// Snapshot is the tasks as just read.
type Snapshot struct {
	Tasks []Task

	// Err is why some of the tasks could not be read, nil if all were.
	Err error
}
