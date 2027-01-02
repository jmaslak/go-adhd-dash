// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// A tasklist can be temporary, set on the tasklists screen: at midnight, in
// the user's time zone, the server moves the tasks moved to it back to the
// bottom of the lists they came from (RunReturns). Where that is is kept with
// the task. A task added there, completed, or moved elsewhere since, stays as
// it is.

// tomorrow is the day a task moved now to a temporary list goes back at the
// start of.
func (u userTasks) tomorrow() string {
	return recurring.DateOf(u.now()).AddDays(1).String()
}

// entryBack is where e goes back to at midnight; ok is false for nowhere.
func entryBack(e tasklist.Entry) (d tasks.Destination, ok bool) {
	return tasks.Destination{List: e.ReturnTo}, e.ReturnTo != ""
}

// withReturns is ts, which are on tasklists, each that is to go back to
// another list at midnight given that list, and a tag saying so. ts must be
// the caller's own.
func withReturns(ts []tasks.Task) []tasks.Task {
	for i, t := range ts {
		if d, ok := entryBack(*t.Entry); ok {
			ts[i].Back = &d
			ts[i].Tags = append(slices.Clip(t.Tags), "back to "+d.List)
		}
	}
	return ts
}

// backLine says where a task goes back to, on the screen for it.
func backLine(d tasks.Destination) line {
	return line{
		{Content: "Goes back to " + d.List + " at midnight.", Color: go3270.Yellow},
		{Content: "PF6 has it stay.", Color: go3270.Blue},
	}
}

// How often tasks to go back are looked for, and how long after failing to
// move a user's it is tried again.
const (
	returnsInterval = time.Minute
	returnsRetry    = 15 * time.Minute
)

// RunReturns moves back each user's tasks that are due to be, from when it
// starts, for those due while the server was not running, until ctx is
// done.
func (cfg Config) RunReturns(ctx context.Context, logf func(string, ...any)) {
	r := newReturnRunner(cfg, logf)
	tick := time.NewTicker(returnsInterval)
	defer tick.Stop()
	for {
		r.run(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// returnRunner moves tasks back.
type returnRunner struct {
	cfg  Config
	logf func(string, ...any)

	// retry is when to try again what failed, by what it was.
	retry map[string]time.Time
}

func newReturnRunner(cfg Config, logf func(string, ...any)) *returnRunner {
	return &returnRunner{cfg: cfg, logf: logf, retry: map[string]time.Time{}}
}

// try does f, called key, unless it failed less than returnsRetry before
// now, logging why it fails.
func (r *returnRunner) try(key string, now time.Time, f func() error) {
	if now.Before(r.retry[key]) {
		return
	}
	delete(r.retry, key)
	if err := f(); err != nil {
		r.logf("moving tasks back: %s: %v", key, err)
		r.retry[key] = now.Add(returnsRetry)
	}
}

// run moves back every task due to be at now.
func (r *returnRunner) run(now time.Time) {
	if r.cfg.Users == nil || r.cfg.Tasklists == nil {
		return
	}
	r.try("reading the users", now, func() error {
		list, _, err := r.cfg.Users.Load()
		if err != nil {
			return err
		}
		for _, u := range list {
			today := recurring.DateOf(now.In(r.cfg.locationFor(&u))).String()
			r.try(fmt.Sprintf("%q's tasklists", u.Name), now, func() error {
				moved, err := r.cfg.Tasklists.ReturnDue(u.ID, today)
				for _, e := range moved {
					r.logf("moved %q's task %q back to %s", u.Name, e.Title, e.List)
				}
				return err
			})
		}
		return nil
	})
}
