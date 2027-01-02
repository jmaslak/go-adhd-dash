// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import "github.com/jmaslak/go-adhd-dash/internal/tasks"

// TaskBackend is everything the task screens need of a user's tasks: those
// on their task screen, any one tasklist's, and the changes to make to them.
// userTasks is the real one.
type TaskBackend interface {
	TaskSource
	TaskAdder

	// ListTasks are the tasks on a tasklist, numbered from 1.
	ListTasks(d tasks.Destination) ([]tasks.Task, error)
}

// listView is one tasklist's tasks as a task screen's: a TaskSource, and a
// TaskAdder that adds only to that list, whose changes go through the
// backend, as those to the user's own tasks do.
type listView struct {
	TaskBackend
	dest tasks.Destination
}

// Snapshot is the list's tasks.
func (v *listView) Snapshot() tasks.Snapshot {
	ts, err := v.ListTasks(v.dest)
	return tasks.Snapshot{Tasks: ts, Err: err}
}

// Destinations is the list alone.
func (v *listView) Destinations() ([]tasks.Destination, error) {
	return []tasks.Destination{v.dest}, nil
}
