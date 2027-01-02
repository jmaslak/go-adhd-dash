// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package tasklist

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStore(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if err := s.Save(1, Entry{Title: "one"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := s.Save(2, Entry{Title: "two"}); err != nil {
		t.Fatal(err)
	}
	reopened := &Store{Dir: s.Dir}
	for owner, n := range map[int]int{1: 10, 2: 1, 3: 0} {
		_, list, err := reopened.Load(owner)
		if err != nil || len(list) != n {
			t.Fatalf("owner %d: %v %v", owner, list, err)
		}
		for i, e := range list {
			if e.ID != i+1 {
				t.Fatal(e)
			}
		}
	}
	path := filepath.Join(s.Dir, "1.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.Save(1, Entry{Title: "new"}) == nil {
		t.Fatal("accepted broken file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatal("broken file overwritten")
	}
}

func TestListChanges(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	original := []List{{Name: Inbox, Shown: true}}
	names := []List{{Name: "Work", Shown: true}, {Name: "Home", Shown: true}}
	if err := s.SetLists(1, original, names); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(1, Entry{Title: "Old destination", List: Inbox}); err == nil {
		t.Fatal("recreated Inbox")
	}
	if err := s.Save(1, Entry{Title: "Call", List: "Work"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]List{{{}, {Name: "Home", Shown: true}}, {{Name: "Home", Shown: true}, {Name: "home", Shown: true}}, {}} {
		if err := s.SetLists(1, names, bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if err := s.SetLists(1, names, []List{{Name: "Office", Shown: true}, {}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLists(1, names, original); err == nil {
		t.Fatal("accepted stale edits")
	}
	_, entries, err := s.Load(1)
	if err != nil || len(entries) != 1 || entries[0].List != "Office" {
		t.Fatal(entries, err)
	}
	for owner, want := range map[int]string{1: "Office", 2: Inbox} {
		got, err := s.Lists(owner)
		if err != nil || len(got) != 1 || got[0].Name != want {
			t.Fatal(got, err)
		}
	}
}

func TestTags(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	// A file from before lists had tags.
	old := `{"categories":["Inbox","Home"],"hidden":["Home"],"last_id":1,"entries":[{"category":"Home","id":1,"title":"Shop"}]}`
	if err := os.WriteFile(filepath.Join(s.Dir, "1.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	lists, entries, err := s.Load(1)
	if err != nil || len(lists) != 2 || lists[0] != (List{Name: "Inbox", Shown: true}) || lists[1] != (List{Name: "Home"}) || len(entries) != 1 || entries[0].List != "Home" {
		t.Fatal(lists, entries, err)
	}
	for _, bad := range []string{"a b", "a,b", "[a]"} {
		if err := s.SetLists(1, lists, []List{lists[0], {Name: "Home", Tag: bad}}); err == nil {
			t.Errorf("accepted tag %q", bad)
		}
	}
	// A tag stays with its list, renamed, and can be taken off.
	tagged := []List{lists[0], {Name: "House", Tag: "home", Shown: true}}
	if err := s.SetLists(1, lists, tagged); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Lists(1); err != nil || len(got) != 2 || got[1] != tagged[1] {
		t.Fatal(got, err)
	}
	untagged := []List{lists[0], {Name: "House", Shown: true}}
	if err := s.SetLists(1, tagged, untagged); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Lists(1); err != nil || got[1] != untagged[1] {
		t.Fatal(got, err)
	}
}

func TestRemoveOwned(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "tasklists")}
	all := func(int) bool { return true }
	if n, err := s.RemoveOwned(all); n != 0 || err != nil {
		t.Fatalf("with no directory: %d, %v", n, err)
	}
	for _, owner := range []int{1, 2, 2} {
		if err := s.Save(owner, Entry{Title: "one"}); err != nil {
			t.Fatal(err)
		}
	}
	// One that cannot be read goes too; files that are no user's do not.
	for _, name := range []string{"3.json", "03.json", "notes.json", ".save-1"} {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.RemoveOwned(func(owner int) bool { return owner != 1 }); n != 2 || err != nil {
		t.Fatalf("removed %d, %v; want 2", n, err)
	}
	if names, err := Files(s.Dir); err != nil || len(names) != 1 || names[0] != "1.json" {
		t.Fatal(names, err)
	}
	if left, err := os.ReadDir(s.Dir); err != nil || len(left) != 4 {
		t.Fatal(left, err)
	}
}

// TestReturn checks tasks moved to a list until a day: they go back then,
// and not before, unless moved again or told to stay.
func TestReturn(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	lists := []List{{Name: "Inbox", Shown: true}, {Name: "Today", Shown: true, Temporary: true}, {Name: "Tonight", Temporary: true}, {Name: "Later", Shown: true}}
	was, err := s.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetLists(1, was, lists); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"back", "moved", "stays", "still", "chain", "home"} {
		if err := s.Save(1, Entry{Title: title, List: "Inbox"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int{1, 2, 3, 5, 6} {
		if err := s.Move(1, id, "Today", 0, "2026-12-30"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Move(1, 2, "Later", 0, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if err := s.CancelReturn(1, 3); err != nil {
		t.Fatal(err)
	}
	// Moved on to another temporary list, it goes back to the first; moved
	// back by hand, nowhere more.
	if err := s.Move(1, 5, "Tonight", 0, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(1, 6, "Inbox", 0, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	// Moved within its list, and edited, it still goes back.
	if err := s.Move(1, 1, "Today", 3, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(1, Entry{ID: 1, Title: "back again"}); err != nil {
		t.Fatal(err)
	}

	// The list it goes back to can be renamed, but not removed.
	now, err := s.Lists(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(1, 4, "Later", 0, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if err := s.Move(1, 6, "Later", 0, ""); err != nil {
		t.Fatal(err)
	}
	if s.SetLists(1, now, []List{{}, now[1], now[2], now[3]}) == nil {
		t.Error("removed the list a task goes back to")
	}
	if err := s.SetLists(1, now, []List{{Name: "In", Shown: true}, now[1], now[2], now[3]}); err != nil {
		t.Fatal(err)
	}

	if moved, err := s.ReturnDue(1, "2026-12-29"); len(moved) != 0 || err != nil {
		t.Errorf("moved back early: %+v, %v", moved, err)
	}
	// Late, as after the server was down, is as good as on the day.
	moved, err := s.ReturnDue(1, "2027-01-02")
	if err != nil || len(moved) != 2 || moved[1].Title != "chain" || moved[1].List != "In" || moved[0].Title != "back again" || moved[0].List != "In" || moved[0].ReturnTo != "" || moved[0].ReturnOn != "" {
		t.Errorf("moved back %+v, %v", moved, err)
	}
	if moved, err := s.ReturnDue(1, "2027-01-02"); len(moved) != 0 || err != nil {
		t.Errorf("moved back twice: %+v, %v", moved, err)
	}
	_, entries, err := s.Load(1)
	if err != nil {
		t.Fatal(err)
	}
	on := map[int]string{}
	for _, e := range entries {
		on[e.ID] = e.List
	}
	if on[1] != "In" || on[2] != "Later" || on[3] != "Today" {
		t.Errorf("tasks on %v", on)
	}
}

// TestOldTrelloFields checks that a task kept when tasks could be moved to
// and from Trello is still read, and stays where it is.
func TestOldTrelloFields(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	old := `{"categories":["Inbox","Today"],"temporary":["Today"],"last_id":1,"entries":[{"category":"Today","id":1,"title":"Shop",` +
		`"return_on":"2026-12-30","return_trello":{"board_id":"b","board":"Home","list_id":"l","list":"Errands"},"card":"c1","card_notes":true}]}`
	if err := os.WriteFile(filepath.Join(s.Dir, "1.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if moved, err := s.ReturnDue(1, "2027-01-01"); len(moved) != 0 || err != nil {
		t.Errorf("moved back %+v, %v", moved, err)
	}
	if err := s.Move(1, 1, "Inbox", 0, ""); err != nil {
		t.Fatal(err)
	}
	if _, entries, err := s.Load(1); err != nil || len(entries) != 1 || entries[0] != (Entry{List: "Inbox", ID: 1, Title: "Shop"}) {
		t.Errorf("read %+v, %v", entries, err)
	}
}
