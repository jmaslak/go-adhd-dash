// Copyright (C) 2026 Joelle Maslak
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
