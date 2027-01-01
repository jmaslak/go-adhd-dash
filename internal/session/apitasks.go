// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// APITaskList is a user's current tasks as the API gives them, as JSON (see
// package web). It is read by programs, some of them AI assistants, so its
// names say what things are.
type APITaskList struct {
	User string `json:"user"`

	// Now is the time where the user is, which "overdue" is as of.
	Now string `json:"now"`

	// Warning says that some tasks are missing or old; "" when none are.
	Warning string `json:"warning,omitempty"`

	Tasks []APITask `json:"tasks"`
}

// APITask is one of them.
type APITask struct {
	Title  string `json:"title"`
	Source string `json:"source"` // "trello", "tasklist" or "recurring"

	// List is the list it is on, "Work / Today" for a Trello board's, and
	// Tag the tag the user gave that list.
	List string `json:"list,omitempty"`
	Tag  string `json:"tag,omitempty"`

	// Due is the day it is due, yyyy-mm-dd, or if it has a time, that too,
	// as RFC 3339 has it. For a recurring task it is when it next comes due,
	// or if it is due now, when it did.
	Due     string `json:"due,omitempty"`
	Overdue bool   `json:"overdue"`

	// ReturnsTo is the list it goes back to at midnight, if it does.
	ReturnsTo string `json:"moves_back_at_midnight_to,omitempty"`
}

// apiWait bounds waiting for Trello, well within the web server's own time
// limit for a reply.
const apiWait = 20 * time.Second

// APITasks is u's tasks as the dashboard lists them, in its order, but for
// the starred checklists: those on the Trello lists and tasklists shown,
// then the recurring tasks due, or due later today.
//
// With all, it is every one of them kept here: those on tasklists not shown,
// after the ones that are, and every recurring task, whenever it is due.
func (cfg Config) APITasks(ctx context.Context, u users.User, all bool) APITaskList {
	return cfg.apiTasksAt(ctx, u, all, time.Now().In(cfg.locationFor(&u)))
}

// apiTasksAt is APITasks at now, where u is.
func (cfg Config) apiTasksAt(ctx context.Context, u users.User, all bool, now time.Time) APITaskList {
	out := APITaskList{User: u.Name, Now: now.Format(time.RFC3339), Tasks: []APITask{}}
	// Why is only logged: it can name the server's files.
	failed := func(err error) {
		log.Printf("api: reading %q's tasks: %v", u.Name, err)
		out.Warning = "Some tasks could not be read just now, so this list may be missing some or be out of date."
	}
	// With no session looking, those kept may be hours old, or none.
	if trello := cfg.tasksFor(&u); trello != nil {
		ctx, cancel := context.WithTimeout(ctx, apiWait)
		err := trello.Wait(ctx)
		cancel()
		if err != nil {
			failed(err)
		}
	}
	if src := cfg.ownTasks(&u); src != nil {
		snap := src.Snapshot()
		if snap.Err != nil {
			failed(snap.Err)
		}
		for _, t := range snap.Tasks {
			if !isRecurring(t) { // those are not all current
				out.Tasks = append(out.Tasks, apiTask(t, now))
			}
		}
	}
	if all && cfg.Tasklists != nil {
		hidden, err := hiddenEntries(cfg.Tasklists, u.ID, now.Location())
		if err != nil {
			failed(err)
		}
		for _, t := range hidden {
			out.Tasks = append(out.Tasks, apiTask(t, now))
		}
	}
	if cfg.Recurring != nil {
		list, err := cfg.Recurring.List(u.ID)
		if err != nil {
			failed(err)
		}
		for _, r := range list {
			if all || currentRecurring(r, now) {
				out.Tasks = append(out.Tasks, APITask{Title: r.Title, Source: "recurring", Due: r.DueAt(now.Location()).Format(time.RFC3339), Overdue: pastDue(r, now)})
			}
		}
	}
	return out
}

// hiddenEntries is the tasks on those of owner's tasklists not shown on the
// task screen, with their due dates in loc.
func hiddenEntries(s *tasklist.Store, owner int, loc *time.Location) ([]tasks.Task, error) {
	lists, entries, err := s.Load(owner)
	if err != nil {
		return nil, err
	}
	lists = slices.DeleteFunc(lists, func(l tasklist.List) bool { return l.Shown })
	for i := range lists {
		lists[i].Shown = true // here they are, so with their tags
	}
	return userTasks{}.withReturns(appendEntries(nil, lists, entries, loc))
}

// apiTask is t, which is not a recurring task, as the API gives it at now.
func apiTask(t tasks.Task, now time.Time) APITask {
	a := APITask{Title: t.Title, Source: "trello", List: t.Dest.String(), Tag: t.Dest.Tag, Overdue: overdue(t, now)}
	if inTasklist(t) {
		a.Source, a.List = "tasklist", t.Dest.List
	}
	if !t.Due.IsZero() {
		due := t.Due.In(now.Location())
		a.Due = due.Format(time.RFC3339)
		if dueAllDay(due) {
			a.Due = due.Format(time.DateOnly)
		}
	}
	if t.Back != nil {
		a.ReturnsTo = t.Back.String()
	}
	return a
}

// currentRecurring reports whether r is on the dashboard at now: due, due
// soon or due later today, unless it is hidden until it is due.
func currentRecurring(r recurring.Task, now time.Time) bool {
	return r.IsDue(now) || !r.HideUntilDue && (dueSoon(r, now) || laterToday(r, now))
}
