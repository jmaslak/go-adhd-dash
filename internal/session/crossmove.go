// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// Tasks move between Trello and the tasklists with their title, due date
// and notes, all that a task on a tasklist has. A card holds more, so it is
// archived, not deleted, and the task keeps its ID: moved to Trello again,
// it is that card again, with its checklists and comments.
//
// Each is made where it is going before it is taken from where it was, so
// that whatever fails, it is at worst on both, never on neither.

// moveToTasklist moves the card t to the tasklist d.
func (u userTasks) moveToTasklist(ctx context.Context, t tasks.Task, d tasks.Destination) error {
	switch {
	case u.trello == nil:
		return errNoTrello
	case u.tasklists == nil:
		return errors.New("tasklists are not available")
	}
	lists, err := u.tasklists.Lists(u.owner)
	if err != nil {
		return err
	}
	temporary := slices.ContainsFunc(lists, func(l tasklist.List) bool { return l.Name == d.List && l.Temporary })
	// For its notes, and in case it was completed or moved since.
	found, why, err := u.trello.Find(ctx, t.CardID, t.Dest.ListID)
	switch {
	case err != nil:
		return err
	case why != "":
		return errors.New(why)
	}
	t.Notes = found.Notes
	e := u.entryOf(t, d.List)
	if temporary {
		chosen, err := u.trello.Destinations()
		if err != nil {
			return err
		}
		var kept []returns.Return
		if u.returns != nil {
			if kept, err = u.returns.List(u.owner); err != nil {
				return err
			}
		}
		home, err := u.cardHome(t, chosen, kept)
		if err != nil {
			return err
		}
		switch {
		case home.BoardID != tasklistBoard:
			e.ReturnOn = u.tomorrow()
			e.ReturnTrello = &tasklist.TrelloList{BoardID: home.BoardID, Board: home.Board, ListID: home.ListID, List: home.List}
		case home.List != d.List:
			e.ReturnOn, e.ReturnTo = u.tomorrow(), home.List
		}
	}
	return u.shelve(ctx, t, e)
}

// entryOf is the card t, with its notes, as a task on the tasklist named list.
func (u userTasks) entryOf(t tasks.Task, list string) tasklist.Entry {
	return tasklist.Entry{List: list, Title: t.Title, Notes: t.Notes, Due: dueField(t.Due, u.now().Location()), Card: t.CardID, CardNotes: true}
}

// shelve adds e, the card t as a task on a tasklist, and archives t.
func (u userTasks) shelve(ctx context.Context, t tasks.Task, e tasklist.Entry) error {
	id, err := u.tasklists.Put(u.owner, e)
	if err != nil {
		return err
	}
	if err := u.trello.Shelve(ctx, t); err != nil {
		// It may have been archived all the same, the reply being lost: e
		// is taken off again only if the card is known to be there.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shelveCheckTimeout)
		defer cancel()
		_, why, findErr := u.trello.Find(ctx, t.CardID, t.Dest.ListID)
		if findErr != nil || why != "" {
			return fmt.Errorf("it is on %s now, but its card may not be archived: %w", e.List, err)
		}
		return errors.Join(err, u.tasklists.Delete(u.owner, id))
	}
	if u.returns != nil {
		return u.returns.Remove(u.owner, t.CardID)
	}
	return nil
}

// shelveCheckTimeout bounds looking for a card that may not be archived.
const shelveCheckTimeout = 10 * time.Second

// moveToTrello moves t, on a tasklist, to the Trello list d.
func (u userTasks) moveToTrello(ctx context.Context, t tasks.Task, d tasks.Destination) error {
	if u.trello == nil {
		return errNoTrello
	}
	// As it is now, not as last shown, so that one moved or completed in
	// another session is not moved again.
	e, err := u.tasklists.Get(u.owner, t.Entry.ID)
	if err != nil {
		return err
	}
	lists, err := u.trello.Destinations()
	if err != nil {
		return err
	}
	var back *tasks.Destination
	if isTemporary(lists, d.ListID) {
		home, ok := entryBack(e)
		if !ok {
			home = tasklistDest(tasklist.List{Name: e.List})
		}
		if home.ListID != d.ListID {
			back = &home
		}
	}
	return u.place(ctx, e, d, back)
}

// place puts e on the Trello list d, to go back to back at midnight (nil for
// nowhere), and takes it off its tasklist.
func (u userTasks) place(ctx context.Context, e tasklist.Entry, d tasks.Destination, back *tasks.Destination) error {
	due, err := parseDue(e.Due, time.Time{}, u.now().Location())
	if err != nil {
		return err
	}
	notes := &e.Notes
	if e.Card != "" && !e.CardNotes {
		// The card has its own, never seen here: these are added to them.
		notes = nil
		if e.Notes != "" {
			card, err := u.trello.Details(ctx, e.Card)
			if err != nil {
				return err
			}
			both := strings.TrimSpace(card.Notes + "\n\n" + e.Notes)
			notes = &both
		}
	}
	cardID, err := u.trello.Place(ctx, e.Card, e.Title, notes, due, d)
	if err != nil {
		return err
	}
	if err := u.tasklists.Delete(u.owner, e.ID); err != nil {
		return fmt.Errorf("it is on %s now, but still on %s too: %w", d, e.List, err)
	}
	if u.returns == nil {
		return nil
	}
	if back == nil {
		err = u.returns.Remove(u.owner, cardID)
	} else {
		err = u.returns.Set(returns.Return{Owner: u.owner, CardID: cardID, At: d.ListID, To: *back, Day: u.tomorrow()})
	}
	if err != nil {
		return fmt.Errorf("it is on %s now, but where it goes back to was not kept: %w", d, err)
	}
	return nil
}

// entryBack is where e goes back to at midnight; ok is false for nowhere.
func entryBack(e tasklist.Entry) (d tasks.Destination, ok bool) {
	if l := e.ReturnTrello; l != nil {
		return tasks.Destination{BoardID: l.BoardID, Board: l.Board, ListID: l.ListID, List: l.List}, true
	}
	return tasklistDest(tasklist.List{Name: e.ReturnTo}), e.ReturnTo != ""
}

// returnCard moves k's card, due to, back to the list it came from, or
// says why it was left alone.
func (r *returnRunner) returnCard(ctx context.Context, u users.User, k returns.Return) (why string, err error) {
	trello := r.cfg.tasksFor(&u)
	if trello == nil {
		return "", errNoTrello
	}
	if k.To.BoardID != tasklistBoard {
		return trello.Return(ctx, k.CardID, k.At, k.To)
	}
	if r.cfg.Tasklists == nil {
		return "", errors.New("tasklists are not available")
	}
	t, why, err := trello.Find(ctx, k.CardID, k.At)
	if why != "" || err != nil {
		return why, err
	}
	t.Dest.ListID = k.At
	lists, err := r.cfg.Tasklists.Lists(u.ID)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(lists, func(l tasklist.List) bool { return l.Name == k.To.List }) {
		return "that tasklist is no longer there", nil
	}
	own := r.ownTasks(u, trello)
	return "", own.shelve(ctx, t, own.entryOf(t, k.To.List))
}

// ownTasks is u's tasks, for moving them back.
func (r *returnRunner) ownTasks(u users.User, trello *tasks.Cache) userTasks {
	return userTasks{trello: trello, tasklists: r.cfg.Tasklists, returns: r.cfg.Returns, owner: u.ID, now: func() time.Time { return time.Now().In(r.cfg.locationFor(&u)) }}
}

// returnToTrello moves each of u's tasks due by today to go back from a
// tasklist to Trello.
func (r *returnRunner) returnToTrello(ctx context.Context, u users.User, today string, now time.Time) error {
	_, entries, err := r.cfg.Tasklists.Load(u.ID)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.ReturnTrello == nil || e.ReturnOn > today {
			continue
		}
		d, _ := entryBack(e)
		r.try(fmt.Sprintf("%q's task %d to %s", u.Name, e.ID, d), now, func() error {
			trello := r.cfg.tasksFor(&u)
			if trello == nil {
				return errNoTrello
			}
			ctx, cancel := context.WithTimeout(ctx, taskChangeTimeout)
			defer cancel()
			boards, err := trello.Boards(ctx)
			if err != nil {
				return err
			}
			if !tasks.IsOpen(boards, d) {
				r.logf("left %q's task %q where it is, not back to %s: that list is no longer open", u.Name, e.Title, d)
				return r.cfg.Tasklists.CancelReturn(u.ID, e.ID)
			}
			if err := r.ownTasks(u, trello).place(ctx, e, d, nil); err != nil {
				return err
			}
			r.logf("moved %q's task %q back to %s", u.Name, e.Title, d)
			return nil
		})
	}
	return nil
}
