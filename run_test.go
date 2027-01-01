// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package main

import (
	"flag"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/backup"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/timers"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// testOptions are the options args give, over ones keeping every file in a
// directory of the test's own, with the hardware and other ports off.
func testOptions(t *testing.T, args ...string) options {
	t.Helper()
	dir := t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	o, err := parseOptions(flag.NewFlagSet("test", flag.ContinueOnError), append([]string{
		"-flag=false", "-streamdeck=false", "-http-port=0", "-host=127.0.0.1",
		"-db", in("dash.db"), "-users-file", in("users.json"), "-audit-log", in("audit.log"),
		"-checklist-json", in("checklists.json"), "-backup-dir", in("backup"),
		"-tls-domain-file", in("domain.txt"), "-tls-dir", in("certs"), "-web3270-file", in("web3270.txt"),
	}, args...))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// TestRunListenFails checks that a port in use is an error returned, with
// everything started before it stopped: the lock on the files is let go.
func TestRunListenFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck
	o := testOptions(t, "-port", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	if err := run(o); err == nil || !strings.Contains(err.Error(), "listen on") {
		t.Fatalf("run returned %v, want it unable to listen", err)
	}
	unlock, err := backup.Lock(o.files().LockPath())
	if err != nil {
		t.Fatalf("the files are still locked: %v", err)
	}
	unlock()
}

func TestRunBackupAndRestore(t *testing.T) {
	if err := run(testOptions(t, "-backup", "-restore", "x")); err == nil {
		t.Error("-backup and -restore were accepted together")
	}
	if err := run(testOptions(t, "-tls-import-cert", "x")); err == nil {
		t.Error("-tls-import-cert was accepted without its key")
	}
}

// TestOpenStores checks that what is no one's becomes the admin's, and what
// is of a user no longer there is removed.
func TestOpenStores(t *testing.T) {
	o := testOptions(t)
	database, err := db.Open(o.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close() //nolint:errcheck
	list := []users.User{{ID: 1, Name: "admin", Admin: true}, {ID: 2, Name: "bob"}}
	kept, err := openStores(database, o, list)
	if err != nil {
		t.Fatal(err)
	}
	if err := kept.checklists.Update(func(lists *[]checklist.Checklist, nextID func() int) error {
		for _, owner := range []int{0, 2, 9} {
			*lists = append(*lists, checklist.Checklist{ID: nextID(), Name: "of " + strconv.Itoa(owner), Owner: owner})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []int{2, 9} {
		lists, err := kept.tasklists.Lists(owner)
		if err != nil {
			t.Fatal(err)
		}
		if err := kept.tasklists.SetLists(owner, lists, append(slices.Clone(lists), tasklist.List{Name: "Errands", Shown: true})); err != nil {
			t.Fatal(err)
		}
		if err := kept.timers.Start(owner, timers.Timer{Total: time.Hour, End: time.Now().Add(time.Hour), Note: "x"}); err != nil {
			t.Fatal(err)
		}
	}

	if kept, err = openStores(database, o, list); err != nil {
		t.Fatal(err)
	}
	lists, err := kept.checklists.Load()
	if err != nil {
		t.Fatal(err)
	}
	owners := map[string]int{}
	for _, l := range lists {
		owners[l.Name] = l.Owner
	}
	if len(owners) != 2 || owners["of 0"] != 1 || owners["of 2"] != 2 {
		t.Errorf("checklists' owners are %v", owners)
	}
	for owner, want := range map[int]bool{2: true, 9: false} {
		lists, err := kept.tasklists.Lists(owner)
		if got := slices.ContainsFunc(lists, func(l tasklist.List) bool { return l.Name == "Errands" }); err != nil || got != want {
			t.Errorf("user %d has tasklists %v (%v); want Errands among them: %v", owner, lists, err, want)
		}
	}
	if _, ok, _ := kept.timers.Get(2); !ok {
		t.Error("bob's timer was removed")
	}
	if _, ok, _ := kept.timers.Get(9); ok {
		t.Error("the timer of a user no longer there was kept")
	}
}
