// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package returns keeps, in the server's SQLite database (see package db),
// which Trello cards are to go back at midnight to the lists they were moved
// from, until they have, and which list each card was last seen on, so that
// one moved at Trello can go back too (Sync). A task on a tasklist keeps
// where it goes back to with it (see package tasklist).
package returns

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// Return is one card to go back.
type Return struct {
	Owner  int // whose Trello account moves it
	CardID string

	// At is the ID of the list the card was put on. Anywhere else, it has
	// been moved since, and stays there.
	At string

	// To is the list it goes back to; its tag is not kept.
	To tasks.Destination

	// Day is the day, yyyy-mm-dd, it goes back at the start of, in its
	// owner's time zone.
	Day string
}

// schema makes the database's tables: returns, one row for each card to go
// back, and card_homes, one for each open card of a user with a temporary
// list, the list it would go back to if found on a temporary one.
const schema = `
CREATE TABLE IF NOT EXISTS returns (
	owner    INTEGER NOT NULL,
	card     TEXT    NOT NULL,
	at_list  TEXT    NOT NULL,
	board_id TEXT    NOT NULL,
	board    TEXT    NOT NULL,
	list_id  TEXT    NOT NULL,
	list     TEXT    NOT NULL,
	day      TEXT    NOT NULL,
	PRIMARY KEY (owner, card)
);
CREATE TABLE IF NOT EXISTS card_homes (
	owner    INTEGER NOT NULL,
	card     TEXT    NOT NULL,
	board_id TEXT    NOT NULL,
	board    TEXT    NOT NULL,
	list_id  TEXT    NOT NULL,
	list     TEXT    NOT NULL,
	PRIMARY KEY (owner, card)
);
`

// Store reads and writes the returns. One Store is shared by every session.
type Store struct {
	db *sql.DB
}

// New keeps the returns in db, which its opener closes, making their table
// if it is not there.
func New(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("making the returns' tables: %w", err)
	}
	return &Store{db: db}, nil
}

// List returns owner's cards to go back.
func (s *Store) List(owner int) ([]Return, error) {
	rows, err := s.db.Query(`SELECT owner, card, at_list, board_id, board, list_id, list, day FROM returns WHERE owner = ? ORDER BY day, card`, owner)
	if err != nil {
		return nil, fmt.Errorf("reading the cards to go back: %w", err)
	}
	var out []Return
	for rows.Next() {
		var r Return
		if err := rows.Scan(&r.Owner, &r.CardID, &r.At, &r.To.BoardID, &r.To.Board, &r.To.ListID, &r.To.List, &r.Day); err != nil {
			rows.Close() //nolint:errcheck
			return nil, fmt.Errorf("reading the cards to go back: %w", err)
		}
		out = append(out, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("reading the cards to go back: %w", err)
	}
	return out, nil
}

// Set keeps r, in place of any other of its owner's for the same card.
func (s *Store) Set(r Return) error {
	if r.Owner <= 0 {
		return errors.New("a card to go back is a logged-in user's")
	}
	if err := set(s.db, r); err != nil {
		return fmt.Errorf("keeping where a card goes back to: %w", err)
	}
	return nil
}

// Remove forgets owner's card's return, if it has one.
func (s *Store) Remove(owner int, cardID string) error {
	if _, err := s.db.Exec(`DELETE FROM returns WHERE owner = ? AND card = ?`, owner, cardID); err != nil {
		return fmt.Errorf("removing where a card goes back to: %w", err)
	}
	return nil
}

// Done forgets r, once it has been seen to, but not another kept for the
// card since.
func (s *Store) Done(r Return) error {
	if _, err := s.db.Exec(`DELETE FROM returns WHERE owner = ? AND card = ? AND at_list = ? AND day = ?`, r.Owner, r.CardID, r.At, r.Day); err != nil {
		return fmt.Errorf("removing where a card goes back to: %w", err)
	}
	return nil
}

// set writes r.
func set(db execer, r Return) error {
	_, err := db.Exec(`INSERT OR REPLACE INTO returns (owner, card, at_list, board_id, board, list_id, list, day) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Owner, r.CardID, r.At, r.To.BoardID, r.To.Board, r.To.ListID, r.To.List, r.Day)
	return err
}

// Stay has owner's card stay on the list on, forgetting its return, if it
// has one, and that it was seen anywhere else.
func (s *Store) Stay(owner int, cardID string, on tasks.Destination) error {
	if err := s.Remove(owner, cardID); err != nil {
		return err
	}
	if err := setHome(s.db, owner, cardID, on); err != nil {
		return fmt.Errorf("keeping where a card is: %w", err)
	}
	return nil
}

// Home is the list owner's card would go back to if it was moved at Trello;
// ok is false if it has not been seen.
func (s *Store) Home(owner int, cardID string) (d tasks.Destination, ok bool, err error) {
	err = s.db.QueryRow(`SELECT board_id, board, list_id, list FROM card_homes WHERE owner = ? AND card = ?`, owner, cardID).Scan(&d.BoardID, &d.Board, &d.ListID, &d.List)
	if errors.Is(err, sql.ErrNoRows) {
		return tasks.Destination{}, false, nil
	}
	if err != nil {
		return tasks.Destination{}, false, fmt.Errorf("reading where a card was: %w", err)
	}
	return d, true, nil
}

// Forget forgets where owner's cards were seen, as for one with no
// temporary list. Their returns are kept.
func (s *Store) Forget(owner int) error {
	if _, err := s.db.Exec(`DELETE FROM card_homes WHERE owner = ?`, owner); err != nil {
		return fmt.Errorf("forgetting where cards were: %w", err)
	}
	return nil
}

// execer is a database, or a transaction on it.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// setHome keeps d as where owner's card goes back to if moved at Trello.
func setHome(db execer, owner int, cardID string, d tasks.Destination) error {
	_, err := db.Exec(`INSERT OR REPLACE INTO card_homes (owner, card, board_id, board, list_id, list) VALUES (?, ?, ?, ?, ?, ?)`,
		owner, cardID, d.BoardID, d.Board, d.ListID, d.List)
	return err
}

// Seen is an open card, as found at Trello.
type Seen struct {
	CardID string
	On     tasks.Destination // Temporary if that list is
	Day    string            // the day it goes back, if it was moved there since last seen
}

// Sync takes cards, every open card owner can see, as where they are now.
// One found on a temporary list, that was last seen on another, is to go
// back to that one; found there with nowhere seen before, it stays. lists
// are the IDs of the open lists, there being no going back to any other.
//
// The cards were read before Sync, and one may have been moved here since:
// what that leaves wrong, the next Sync puts right, and a return is never
// acted on for a card not where it says.
func (s *Store) Sync(owner int, cards []Seen, lists map[string]bool) error {
	fail := func(err error) error { return fmt.Errorf("keeping where cards are: %w", err) }
	kept, err := s.List(owner)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op once committed
	rows, err := tx.Query(`SELECT card, board_id, board, list_id, list FROM card_homes WHERE owner = ?`, owner)
	if err != nil {
		return fail(err)
	}
	homes := map[string]tasks.Destination{}
	for rows.Next() {
		var id string
		var d tasks.Destination
		if err := rows.Scan(&id, &d.BoardID, &d.Board, &d.ListID, &d.List); err != nil {
			rows.Close() //nolint:errcheck
			return fail(err)
		}
		homes[id] = d
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fail(err)
	}
	going := map[string]Return{}
	for _, r := range kept {
		going[r.CardID] = r
	}

	seen := map[string]bool{}
	for _, c := range cards {
		seen[c.CardID] = true
		on := c.On
		on.Tag, on.Temporary = "", false // neither is kept
		r, returning := going[c.CardID]
		if returning && r.At == on.ListID {
			continue // known already, though the list may not be temporary now
		}
		home, known := homes[c.CardID]
		if !c.On.Temporary {
			if !known || home != on {
				if err := setHome(tx, owner, c.CardID, on); err != nil {
					return fail(err)
				}
			}
			// Moved off the temporary list at Trello; if it is put back
			// there, this is where it goes.
			if returning && r.To != on {
				r.To = on
				if err := set(tx, r); err != nil {
					return fail(err)
				}
			}
			continue
		}
		if returning {
			home, known = r.To, true // on from another temporary list
		}
		if !known || !lists[home.ListID] {
			if err := setHome(tx, owner, c.CardID, on); err != nil {
				return fail(err)
			}
			continue
		}
		if home.ListID == on.ListID {
			continue
		}
		if err := set(tx, Return{Owner: owner, CardID: c.CardID, At: on.ListID, To: home, Day: c.Day}); err != nil {
			return fail(err)
		}
	}
	for id := range homes {
		if seen[id] {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM card_homes WHERE owner = ? AND card = ?`, owner, id); err != nil {
			return fail(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	return nil
}

// RemoveOwned removes every return, and where every card was seen, whose
// owner gone says is gone, reporting how many returns there were.
func (s *Store) RemoveOwned(gone func(owner int) bool) (int, error) {
	rows, err := s.db.Query(`SELECT owner FROM returns UNION SELECT owner FROM card_homes`)
	if err != nil {
		return 0, fmt.Errorf("removing returns: %w", err)
	}
	var owners []int
	for rows.Next() {
		var owner int
		if err := rows.Scan(&owner); err != nil {
			rows.Close() //nolint:errcheck
			return 0, fmt.Errorf("removing returns: %w", err)
		}
		if gone(owner) {
			owners = append(owners, owner)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("removing returns: %w", err)
	}
	n := 0
	for _, owner := range owners {
		if err := s.Forget(owner); err != nil {
			return n, err
		}
		res, err := s.db.Exec(`DELETE FROM returns WHERE owner = ?`, owner)
		if err != nil {
			return n, fmt.Errorf("removing returns: %w", err)
		}
		removed, err := res.RowsAffected()
		if err != nil {
			return n, fmt.Errorf("removing returns: %w", err)
		}
		n += int(removed)
	}
	return n, nil
}
