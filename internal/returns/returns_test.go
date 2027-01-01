// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package returns

import (
	"path/filepath"
	"testing"

	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

func TestStore(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "adhd-dash.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() }) //nolint:errcheck
	if _, err := New(d); err != nil {
		t.Fatal(err)
	}
	s, err := New(d) // the table there already
	if err != nil {
		t.Fatal(err)
	}
	check := func(owner int, want ...Return) {
		t.Helper()
		got, err := s.List(owner)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%d's: %+v, %v; want %+v", owner, got, err, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%+v; want %+v", got[i], want[i])
			}
		}
	}
	set := func(r Return) {
		t.Helper()
		if err := s.Set(r); err != nil {
			t.Fatal(err)
		}
	}
	first := Return{Owner: 1, CardID: "c1", At: "l2", To: tasks.Destination{BoardID: "b1", Board: "Work", ListID: "l1", List: "Today"}, Day: "2026-12-30"}
	other := first
	other.Owner = 2
	if s.Set(Return{CardID: "c1"}) == nil {
		t.Error("kept one of no one's")
	}
	set(first)
	set(other)

	// Another for the card replaces it, and is not taken for it once done.
	second := first
	second.At, second.Day = "l3", "2026-12-31"
	set(second)
	check(1, second)
	if err := s.Done(first); err != nil {
		t.Fatal(err)
	}
	check(1, second)
	if err := s.Done(second); err != nil {
		t.Fatal(err)
	}
	check(1)
	check(2, other)

	set(first)
	if n, err := s.RemoveOwned(func(owner int) bool { return owner == 2 }); n != 1 || err != nil {
		t.Errorf("removed %d, %v", n, err)
	}
	check(2)
	check(1, first)
	if err := s.Remove(1, "c1"); err != nil {
		t.Fatal(err)
	}
	check(1)
}

// TestSync checks where cards found on temporary lists go back to.
func TestSync(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "adhd-dash.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() }) //nolint:errcheck
	s, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	list := func(id string, temporary bool) tasks.Destination {
		return tasks.Destination{BoardID: "b", Board: "Work", ListID: id, List: id, Temporary: temporary}
	}
	home, other := list("home", false), list("other", false)
	today, tonight := list("today", true), list("tonight", true)
	open := map[string]bool{"home": true, "other": true, "today": true, "tonight": true}
	// Each step finds the card on a list, and it is to go back to want.
	step := func(on tasks.Destination, want string) {
		t.Helper()
		if err := s.Sync(1, []Seen{{CardID: "c", On: on, Day: "2026-12-30"}}, open); err != nil {
			t.Fatal(err)
		}
		got := ""
		kept, err := s.List(1)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range kept {
			if r.At == on.ListID {
				got = r.To.ListID
			}
		}
		if got != want {
			t.Errorf("on %s: goes back to %q; want %q", on.ListID, got, want)
		}
	}
	step(today, "") // seen nowhere before
	step(home, "")
	step(today, "home")
	step(tonight, "home") // on from one temporary list to another
	step(other, "")
	step(tonight, "other")
	if err := s.Stay(1, "c", tonight); err != nil {
		t.Fatal(err)
	}
	step(tonight, "")
	step(home, "")
	delete(open, "home") // archived since
	step(today, "")

	// One no longer open is forgotten.
	if err := s.Sync(1, nil, open); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Home(1, "c"); ok || err != nil {
		t.Errorf("still knows a card not open: %v, %v", ok, err)
	}
}
