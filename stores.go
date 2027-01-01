// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package main

import (
	"database/sql"
	"fmt"
	"log"

	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/timers"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// stores are what the database keeps, and the tasklists, kept in files of
// their own.
type stores struct {
	checklists *checklist.Store
	timers     *timers.Store
	recurring  *recurring.Store
	returns    *returns.Store
	tasklists  *tasklist.Store
}

// openStores readies the stores, in database and o.files, for the users in list:
// checklists kept in o.checklistJSON, before there was a database, are
// imported, those made before each was a user's become the admin's, and
// anything of a user no longer there, which no one could reach, is removed.
func openStores(database *sql.DB, o options, list []users.User) (stores, error) {
	var s stores
	known := map[int]bool{}
	for _, u := range list {
		known[u.ID] = true
	}
	gone := func(owner int) bool { return !known[owner] }

	var err error
	if s.checklists, err = checklist.New(database); err != nil {
		return s, err
	}
	if n, err := s.checklists.ImportJSON(o.checklistJSON); err != nil {
		return s, err
	} else if n > 0 {
		log.Printf("imported %d checklists from %s into %s; it is renamed %s.imported", n, o.checklistJSON, o.dbPath, o.checklistJSON)
	}
	// Those of no one are kept, for the admin.
	if n, err := s.checklists.RemoveOwned(func(owner int) bool { return owner != 0 && gone(owner) }); err != nil {
		return s, fmt.Errorf("checklists: %w", err)
	} else if n > 0 {
		log.Printf("removed %d checklists of users no longer there", n)
	}
	if admin, ok := users.Admin(list); ok {
		if n, err := s.checklists.AssignUnowned(admin.ID); err != nil {
			return s, fmt.Errorf("checklists: %w", err)
		} else if n > 0 {
			log.Printf("gave %d checklists with no owner to %q", n, admin.Name)
		}
	}

	if s.timers, err = timers.New(database); err != nil {
		return s, err
	}
	if _, err := s.timers.RemoveOwned(gone); err != nil {
		return s, fmt.Errorf("timers: %w", err)
	}

	if s.recurring, err = recurring.New(database); err != nil {
		return s, err
	}
	if n, err := s.recurring.RemoveOwned(gone); err != nil {
		return s, fmt.Errorf("recurring tasks: %w", err)
	} else if n > 0 {
		log.Printf("removed %d recurring tasks of users no longer there", n)
	}

	if s.returns, err = returns.New(database); err != nil {
		return s, err
	}
	if _, err := s.returns.RemoveOwned(gone); err != nil {
		return s, fmt.Errorf("returns: %w", err)
	}

	s.tasklists = &tasklist.Store{Dir: o.files().Tasklists}
	if n, err := s.tasklists.RemoveOwned(gone); err != nil {
		return s, fmt.Errorf("tasklists: %w", err)
	} else if n > 0 {
		log.Printf("removed %d tasklist tasks of users no longer there", n)
	}
	return s, nil
}
