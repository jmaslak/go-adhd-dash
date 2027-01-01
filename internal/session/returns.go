// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// A list can be temporary, set where lists are chosen (SETTINGS): at
// midnight, in the user's time zone, the server moves the tasks moved to it
// back to the bottom of the lists they came from (RunReturns). For a Trello
// card, where that is is kept in package returns; for a task on a tasklist,
// with the task. A task added there, completed, or moved elsewhere since,
// stays as it is.
//
// A card moved at Trello, rather than here, is found by looking at where
// every card is now and then, and comparing. Trello's own history of a card
// is no use: it is lost when the card changes boards.

// TaskReturner has a task that is to go back stay. userTasks is the real
// one.
type TaskReturner interface {
	// CancelReturn has t stay where it is.
	CancelReturn(t tasks.Task) error
}

// errNoReturns is the error of having a task stay where none go back.
var errNoReturns = errors.New("moving tasks back is not available")

// tomorrow is the day a task moved now to a temporary list goes back at the
// start of.
func (u userTasks) tomorrow() string {
	return recurring.DateOf(u.now()).AddDays(1).String()
}

// moveCard moves the card t to d, keeping where it goes back to if d is
// temporary, and forgetting any kept if not.
func (u userTasks) moveCard(ctx context.Context, t tasks.Task, d tasks.Destination) error {
	switch {
	case u.trello == nil:
		return errNoTrello
	case u.returns == nil || d.ListID == t.Dest.ListID:
		return u.trello.Move(ctx, t, d)
	}
	lists, err := u.trello.Destinations()
	if err != nil {
		return err
	}
	kept, err := u.returns.List(u.owner)
	if err != nil {
		return err
	}
	home, err := u.cardHome(t, lists, kept)
	if err != nil {
		return err
	}
	was := slices.IndexFunc(kept, func(r returns.Return) bool { return r.CardID == t.CardID })
	if !isTemporary(lists, d.ListID) || home.ListID == d.ListID {
		if err := u.trello.Move(ctx, t, d); err != nil {
			return err
		}
		if !slices.ContainsFunc(lists, func(l tasks.Destination) bool { return l.Temporary }) {
			return u.returns.Remove(u.owner, t.CardID)
		}
		return u.returns.Stay(u.owner, t.CardID, d)
	}
	// Kept before the card is moved, so that a card moved is never left
	// there for good unsaid. If it is not moved, any kept before stands.
	if err := u.returns.Set(returns.Return{Owner: u.owner, CardID: t.CardID, At: d.ListID, To: home, Day: u.tomorrow()}); err != nil {
		return err
	}
	if err := u.trello.Move(ctx, t, d); err != nil {
		if was >= 0 {
			return errors.Join(err, u.returns.Set(kept[was]))
		}
		return errors.Join(err, u.returns.Remove(u.owner, t.CardID))
	}
	return nil
}

// isTemporary reports whether the one of lists with ID id is temporary.
func isTemporary(lists []tasks.Destination, id string) bool {
	return slices.ContainsFunc(lists, func(l tasks.Destination) bool { return l.ListID == id && l.Temporary })
}

// cardHome is where the card t goes back to if moved to a temporary list:
// the list it is on, or if that is temporary too, where it was before it.
// lists are those its user chose, and kept their returns.
func (u userTasks) cardHome(t tasks.Task, lists []tasks.Destination, kept []returns.Return) (tasks.Destination, error) {
	i := slices.IndexFunc(kept, func(r returns.Return) bool { return r.CardID == t.CardID && r.At == t.Dest.ListID })
	if i >= 0 {
		return kept[i].To, nil
	}
	if u.returns != nil && isTemporary(lists, t.Dest.ListID) {
		// It may have been moved there at Trello, and not been found yet.
		if seen, ok, err := u.returns.Home(u.owner, t.CardID); ok || err != nil {
			return seen, err
		}
	}
	return t.Dest, nil
}

// CancelReturn has t stay where it is.
func (u userTasks) CancelReturn(t tasks.Task) error {
	switch {
	case inTasklist(t):
		return u.tasklists.CancelReturn(u.owner, t.Entry.ID)
	case u.returns == nil:
		return errNoReturns
	}
	return u.returns.Stay(u.owner, t.CardID, t.Dest)
}

// CancelReturn has t stay where it is, through the backend.
func (v *listView) CancelReturn(t tasks.Task) error {
	r, ok := v.backend.(TaskReturner)
	if !ok {
		return errNoReturns
	}
	return v.changed(r.CancelReturn(t))
}

// withReturns is ts, each that is to go back to another list at midnight
// given that list, and a tag saying so. ts must be the caller's own, though
// its tags may be shared. A card moved at Trello since is not going back.
func (u userTasks) withReturns(ts []tasks.Task) ([]tasks.Task, error) {
	var kept []returns.Return
	var err error
	if u.returns != nil {
		kept, err = u.returns.List(u.owner)
	}
	for i, t := range ts {
		ts[i].Back = nil
		if inTasklist(t) {
			if d, ok := entryBack(*t.Entry); ok {
				ts[i].Back = &d
			}
		} else if j := slices.IndexFunc(kept, func(r returns.Return) bool { return r.CardID == t.CardID && r.At == t.Dest.ListID }); j >= 0 {
			ts[i].Back = &kept[j].To
		}
		if ts[i].Back != nil {
			ts[i].Tags = append(slices.Clip(t.Tags), "back to "+ts[i].Back.List)
		}
	}
	return ts, err
}

// backLine says where a task goes back to, on the screen for it.
func backLine(d tasks.Destination) line {
	return line{
		{Content: "Goes back to " + d.String() + " at midnight.", Color: go3270.Yellow},
		{Content: "PF6 has it stay.", Color: go3270.Blue},
	}
}

// How often tasks to go back are looked for, how long after failing to move
// one it is tried again, and how often where every card is is read, for
// those moved at Trello.
const (
	syncInterval    = 5 * time.Minute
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
		r.run(ctx, time.Now())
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

	// synced is when each user's cards were last read, by their ID.
	synced map[int]time.Time
}

func newReturnRunner(cfg Config, logf func(string, ...any)) *returnRunner {
	return &returnRunner{cfg: cfg, logf: logf, retry: map[string]time.Time{}, synced: map[int]time.Time{}}
}

// sync reads where u's cards are, if it is time to, so that those moved to
// a temporary list at Trello go back too. It is time once a day has begun,
// before the cards due back are moved, for those moved just before
// midnight. now is where u is.
func (r *returnRunner) sync(ctx context.Context, u users.User, now time.Time) error {
	if u.Trello == nil || !slices.ContainsFunc(u.Trello.Lists, func(l users.TrelloList) bool { return l.Temporary }) {
		delete(r.synced, u.ID)
		return r.cfg.Returns.Forget(u.ID)
	}
	today := recurring.DateOf(now)
	last, before := r.synced[u.ID]
	newDay := !before || !recurring.DateOf(last.In(now.Location())).Equal(today)
	if !newDay && now.Sub(last) < syncInterval {
		return nil
	}
	trello := r.cfg.tasksFor(&u)
	if trello == nil {
		return nil // not linked now
	}
	ctx, cancel := context.WithTimeout(ctx, taskChangeTimeout)
	defer cancel()
	cards, lists, err := trello.Everywhere(ctx)
	if err != nil {
		return err
	}
	// A card can go back to a tasklist.
	if r.cfg.Tasklists != nil {
		tls, err := r.cfg.Tasklists.Lists(u.ID)
		if err != nil {
			return err
		}
		for _, l := range tls {
			lists[tasklistDest(l).ListID] = true
		}
	}
	midnight := today.At(0, now.Location())
	seen := make([]returns.Seen, 0, len(cards))
	for _, c := range cards {
		day := today.AddDays(1)
		// The first look of a day finds those moved the day before, too.
		if newDay && c.Active.Before(midnight) {
			day = today
		}
		seen = append(seen, returns.Seen{CardID: c.CardID, On: c.On, Day: day.String()})
	}
	if err := r.cfg.Returns.Sync(u.ID, seen, lists); err != nil {
		return err
	}
	r.synced[u.ID] = now
	return nil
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
func (r *returnRunner) run(ctx context.Context, now time.Time) {
	if r.cfg.Users == nil {
		return
	}
	r.try("reading the users", now, func() error {
		list, _, err := r.cfg.Users.Load()
		if err != nil {
			return err
		}
		for _, u := range list {
			local := now.In(r.cfg.locationFor(&u))
			today := recurring.DateOf(local).String()
			if r.cfg.Tasklists != nil {
				r.try(fmt.Sprintf("%q's tasklists", u.Name), now, func() error {
					moved, err := r.cfg.Tasklists.ReturnDue(u.ID, today)
					for _, e := range moved {
						r.logf("moved %q's task %q back to %s", u.Name, e.Title, e.List)
					}
					return err
				})
			}
			if r.cfg.Tasklists != nil {
				r.try(fmt.Sprintf("%q's tasks from Trello", u.Name), now, func() error { return r.returnToTrello(ctx, u, today, now) })
			}
			if r.cfg.Returns == nil {
				continue
			}
			r.try(fmt.Sprintf("finding %q's cards", u.Name), now, func() error { return r.sync(ctx, u, local) })
			r.try(fmt.Sprintf("%q's cards", u.Name), now, func() error {
				kept, err := r.cfg.Returns.List(u.ID)
				if err != nil {
					return err
				}
				for _, k := range kept {
					if k.Day > today {
						continue
					}
					r.try(fmt.Sprintf("%q's card %s to %s", u.Name, k.CardID, k.To), now, func() error {
						ctx, cancel := context.WithTimeout(ctx, taskChangeTimeout)
						defer cancel()
						why, err := r.returnCard(ctx, u, k)
						if err != nil {
							return err
						}
						if why == "" {
							r.logf("moved %q's card %s back to %s", u.Name, k.CardID, k.To)
						} else {
							r.logf("left %q's card %s where it is, not back to %s: %s", u.Name, k.CardID, k.To, why)
						}
						return r.cfg.Returns.Done(k)
					})
				}
				return nil
			})
		}
		return nil
	})
}
