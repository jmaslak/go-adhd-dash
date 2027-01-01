// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package users

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPIKey(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "users.json"))
	if _, ok, err := s.APIUser("x"); ok || err != nil {
		t.Errorf("with no file: %v, %v", ok, err)
	}
	if _, _, err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(list *[]User, nextID func() int) error {
		*list = append(*list, User{ID: nextID(), Name: "amy"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	first, second := NewAPIKey(), NewAPIKey()
	if first == second || len(first) < 26 {
		t.Fatalf("keys %q, %q", first, second)
	}
	is := func(key, want string) {
		t.Helper()
		u, ok, err := s.APIUser(key)
		if err != nil || ok != (want != "") || u.Name != want {
			t.Errorf("%q is %q's, %v, %v; want %q's", key, u.Name, ok, err, want)
		}
	}
	set := func(key string) {
		t.Helper()
		if err := s.SetAPIKey(2, key); err != nil {
			t.Fatal(err)
		}
	}
	is("", "") // no one has a key, which is not having a blank one
	set(first)
	is(first, "amy")
	is("", "")
	data, err := os.ReadFile(s.Path())
	if err != nil || strings.Contains(string(data), first) {
		t.Errorf("the key itself is in the file, %v", err)
	}
	set(second)
	is(first, "")
	is(second, "amy")
	if err := s.Update(func(list *[]User, _ func() int) error { (*list)[1].Restricted = true; return nil }); err != nil {
		t.Fatal(err)
	}
	is(second, "")
	if err := s.Update(func(list *[]User, _ func() int) error { (*list)[1].Restricted = false; return nil }); err != nil {
		t.Fatal(err)
	}
	set("")
	is(second, "")
	if s.SetAPIKey(99, first) == nil {
		t.Error("gave no one a key")
	}
}
