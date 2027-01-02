// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// TestAPITasks checks that the API gives the dashboard's tasks, and says when
// some are missing.
func TestAPITasks(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{Tasklists: &tasklist.Store{Dir: dir}, Recurring: openRecurring(t)}
	user := users.User{ID: 7, Name: "demo"}
	id := user.ID
	if err := cfg.Tasklists.Save(id, tasklist.Entry{Title: "Call", Due: "2026-12-28"}); err != nil {
		t.Fatal(err)
	}
	day := recurring.NewDate(2026, 12, 29)
	for title, r := range map[string]recurring.Task{
		"due":    {At: 9 * 60, Start: day},
		"later":  {At: 22 * 60, Start: day},
		"hidden": {At: 22 * 60, Start: day, HideUntilDue: true},
		"future": {At: 9 * 60, Start: day.AddDays(3)},
	} {
		r.Owner, r.Title, r.Schedule, r.Interval = id, title, recurring.Every, 7
		if _, err := cfg.Recurring.Add(r, day); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, dueZone)
	got := cfg.apiTasksAt(user, false, now)
	by := map[string]APITask{}
	for _, a := range got.Tasks {
		by[a.Title] = a
	}
	if got.Warning != "" || got.User != "demo" || got.Now != "2026-12-29T15:00:00-07:00" {
		t.Errorf("got %+v", got)
	}
	if a := by["Call"]; a != (APITask{Title: "Call", Source: "tasklist", List: "Inbox", Due: "2026-12-28", Overdue: true}) {
		t.Errorf("a tasklist's: %+v", a)
	}
	if a := by["due"]; a != (APITask{Title: "due", Source: "recurring", Due: "2026-12-29T09:00:00-07:00", Overdue: true}) {
		t.Errorf("a recurring one: %+v", a)
	}
	_, later := by["later"]
	_, hidden := by["hidden"]
	_, future := by["future"]
	if !later || hidden || future {
		t.Errorf("recurring: later %v, hidden %v, future %v", later, hidden, future)
	}

	// All of them: those on a tasklist not shown, and every recurring one,
	// due when it next is.
	was, err := cfg.Tasklists.Lists(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Tasklists.SetLists(id, was, append(was, tasklist.List{Name: "Someday", Tag: "some"})); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Tasklists.Save(id, tasklist.Entry{Title: "Paint", List: "Someday"}); err != nil {
		t.Fatal(err)
	}
	current := cfg.apiTasksAt(user, false, now)
	every := cfg.apiTasksAt(user, true, now)
	if len(current.Tasks) != len(got.Tasks) || len(every.Tasks) != len(got.Tasks)+3 || every.Warning != "" {
		t.Errorf("%d current, %d in all, %q; were %d", len(current.Tasks), len(every.Tasks), every.Warning, len(got.Tasks))
	}
	for _, want := range []APITask{
		{Title: "Paint", Source: "tasklist", List: "Someday", Tag: "some"},
		{Title: "hidden", Source: "recurring", Due: "2026-12-29T22:00:00-07:00"},
		{Title: "future", Source: "recurring", Due: "2027-01-01T09:00:00-07:00"},
	} {
		if !slices.Contains(every.Tasks, want) {
			t.Errorf("all lack %+v", want)
		}
	}

	// A file that cannot be read: the rest, without the server's reasons.
	if err := os.WriteFile(filepath.Join(dir, "7.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = cfg.apiTasksAt(user, false, now)
	if got.Warning == "" || strings.Contains(got.Warning, dir) || len(got.Tasks) != 2 {
		t.Errorf("with the tasklists unreadable: %+v", got)
	}

	// None is an empty list, not null.
	data, err := json.Marshal(Config{}.apiTasksAt(users.User{ID: 9, Name: "amy"}, false, now))
	if err != nil || !strings.Contains(string(data), `"tasks":[]`) {
		t.Errorf("no tasks: %s, %v", data, err)
	}
}

func TestAPIKeyScreen(t *testing.T) {
	store := users.NewStore(filepath.Join(t.TempDir(), "users.json"))
	if _, _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	u := &users.User{ID: 1, Name: "admin"}
	var k apiKeyState
	var logged strings.Builder
	key := func(aid go3270.AID, served bool) string {
		t.Helper()
		k.handle(go3270.Response{AID: aid}, store, u, served, func(f string, a ...any) { logged.WriteString(f) })
		has, err := hasAPIKey(store, 1)
		return strings.Join(screenText(t, buildAPIKey(24, 80, now, u.Name, has, err, &k), 24, 80), "\n")
	}
	works := func(url string) bool {
		t.Helper()
		_, ok, err := store.APIUser(strings.Split(url, "/")[4])
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if text := key(go3270.AIDPF5, true); !k.isError || !strings.Contains(text, "is not set up; ask an admin") || !strings.Contains(text, "none set") {
		t.Errorf("no site:\n%s", text)
	}
	// Long enough that the address takes two rows, to be joined.
	if err := store.SetSite(&users.Site{BaseURL: "http://a-rather-long-name-for-a-server.adhd.example.com/"}); err != nil {
		t.Fatal(err)
	}
	if key(go3270.AIDPF5, false); !k.isError {
		t.Error("made a key with no web pages served")
	}
	text := key(go3270.AIDPF5, true)
	first := k.url
	if first == "" || !works(first) || !strings.Contains(text, "It is not https") || !strings.Contains(text, first[:76]) || !strings.Contains(text, first[76:]) {
		t.Fatalf("made %q, %q:\n%s", first, k.message, text)
	}

	// Replacing it, or removing it, asks first, each for itself.
	key(go3270.AIDPF5, true)
	key(go3270.AIDPF6, true)
	if !works(first) || k.armed != go3270.AIDPF6 {
		t.Errorf("changed without asking: %q", k.message)
	}
	key(go3270.AIDEnter, true)
	key(go3270.AIDPF5, true)
	key(go3270.AIDPF5, true)
	second := k.url
	if second == first || works(first) || !works(second) {
		t.Errorf("replacing: %q", k.message)
	}
	key(go3270.AIDPF6, true)
	if text := key(go3270.AIDPF6, true); works(second) || strings.Contains(text, "/api/") || !strings.Contains(text, "none set") {
		t.Errorf("removing:\n%s", text)
	}
	if strings.Contains(logged.String(), "/api/") {
		t.Errorf("logged %s", logged.String())
	}
	if !k.handle(go3270.Response{AID: go3270.AIDPF3}, store, u, true, noLog) {
		t.Error("PF3 did not leave")
	}
}
