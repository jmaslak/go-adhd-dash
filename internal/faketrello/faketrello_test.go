// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package faketrello

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// fakeCache is a task cache reading a new fake through the real Trello
// client, as the server does with -trello-url.
func fakeCache(t *testing.T) *tasks.Cache {
	t.Helper()
	srv := httptest.NewServer(New(time.Now()))
	t.Cleanup(srv.Close)
	cfg := tasks.Config{APIKey: Key, Token: Token, BaseURL: srv.URL + "/"}
	return tasks.NewCache(func() (tasks.Config, error) { return cfg, nil })
}

// titles are the titles of ts, in order.
func titles(ts []tasks.Task) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Title)
	}
	return out
}

// TestBoardsAndCards checks that the real client reads the boards, their
// lists, and a list's cards in order.
func TestBoardsAndCards(t *testing.T) {
	c := fakeCache(t)
	ctx := context.Background()
	boards, err := c.Boards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(boards) != 3 || boards[0].Name != "Work" || len(boards[0].Lists) != 3 || boards[0].Lists[0].Name != "Today" {
		t.Fatalf("boards are %+v", boards)
	}
	cards, err := c.Cards(ctx, tasks.Destination{ListID: "l-today"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 12 || cards[0].Title != "Reply to Dana's email about the budget" {
		t.Errorf("Today's cards are %q", titles(cards))
	}
	if _, err := c.Cards(ctx, tasks.Destination{ListID: "nope"}); err == nil {
		t.Error("an unknown list was read")
	}
}

// TestChanges checks that adding, renaming, reordering, moving and
// completing cards through the real client each take, and last.
func TestChanges(t *testing.T) {
	c := fakeCache(t)
	ctx := context.Background()
	today := tasks.Destination{BoardID: "b-work", ListID: "l-today"}
	errands := tasks.Destination{BoardID: "b-home", ListID: "l-errands"}
	read := func(d tasks.Destination) []tasks.Task {
		t.Helper()
		cards, err := c.Cards(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}

	if _, err := c.Add(ctx, "Water the plants", time.Time{}, today); err != nil {
		t.Fatal(err)
	}
	cards := read(today)
	if got := cards[len(cards)-1].Title; got != "Water the plants" {
		t.Errorf("last card is %q, want the one added", got)
	}

	if err := c.Rename(ctx, cards[0], "Reply to Dana"); err != nil {
		t.Fatal(err)
	}
	if got := read(today)[0].Title; got != "Reply to Dana" {
		t.Errorf("first card is %q after renaming", got)
	}

	if err := c.Reposition(ctx, cards[3], "top"); err != nil {
		t.Fatal(err)
	}
	if got := read(today)[0].Title; got != cards[3].Title {
		t.Errorf("first card is %q, want %q moved to the top", got, cards[3].Title)
	}

	if err := c.Move(ctx, cards[1], errands); err != nil {
		t.Fatal(err)
	}
	if got := titles(read(errands)); got[len(got)-1] != cards[1].Title {
		t.Errorf("errands are %q, want %q moved to the bottom", got, cards[1].Title)
	}

	if err := c.Archive(ctx, cards[2]); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(titles(read(today)), cards[2].Title) {
		t.Errorf("%q is still listed once completed", cards[2].Title)
	}
}

// TestDetails checks a card with notes, a due date, labels, a checklist
// and comments, as the details screen reads it.
func TestDetails(t *testing.T) {
	c := fakeCache(t)
	d, err := c.Details(context.Background(), "card-2")
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Finish the quarterly report draft" || d.Notes == "" || d.Due.IsZero() {
		t.Errorf("details are %+v", d)
	}
	if !slices.Equal(d.Labels, []string{"urgent", "writing"}) {
		t.Errorf("labels are %q", d.Labels)
	}
	if len(d.Checklists) != 1 || len(d.Checklists[0].Items) != 3 || !d.Checklists[0].Items[0].Done {
		t.Errorf("checklists are %+v", d.Checklists)
	}
	if len(d.Comments) != 2 || d.Comments[0].Author != "Dana Smith" {
		t.Errorf("comments are %+v", d.Comments)
	}
}

// TestCredentials checks that only Key and Token are let in.
func TestCredentials(t *testing.T) {
	srv := httptest.NewServer(New(time.Now()))
	defer srv.Close()
	for _, q := range []string{"", "?key=" + Key, "?key=" + Key + "&token=wrong", "?key=wrong&token=" + Token} {
		resp, err := http.Get(srv.URL + "/1/members/me" + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%q: status %d, want 401", q, resp.StatusCode)
		}
	}
	name, err := tasks.Member(context.Background(), tasks.Config{APIKey: Key, Token: Token, BaseURL: srv.URL + "/"})
	if err != nil || name != Username {
		t.Errorf("member is %q, %v", name, err)
	}
}

// TestSeed checks that a new users file is readied with a user who can log
// in and is linked to the fake's lists, and that seeding again puts a
// changed password back.
func TestSeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.json")
	ctx := context.Background()
	if err := Seed(ctx, path, "demo", "dashdemo"); err != nil {
		t.Fatal(err)
	}
	store := users.NewStore(path)
	list, client, err := store.TrelloClient()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(u users.User) bool { return u.Name == "demo" })
	if i < 0 || len(list) != 2 {
		t.Fatalf("users are %+v; want admin and demo", list)
	}
	u := list[i]
	if !u.TrelloLinked(client) || len(u.Trello.Lists) != len(LinkedLists) || u.Trello.Lists[0].Board != "Work" || u.Trello.Lists[0].Tag != "today" {
		t.Errorf("demo's link is %+v, client %+v", u.Trello, client)
	}
	if _, ok, err := store.Authenticate(ctx, "demo", "dashdemo"); !ok || err != nil {
		t.Errorf("demo cannot log in: %v", err)
	}

	if err := store.Update(func(list *[]users.User, _ func() int) error {
		(*list)[i].Password = "changed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := Seed(ctx, path, "demo", "dashdemo"); err != nil {
		t.Fatal(err)
	}
	if list, _, _ := store.Load(); len(list) != 2 {
		t.Errorf("seeding again made %d users", len(list))
	}
	if _, ok, _ := store.Authenticate(ctx, "demo", "dashdemo"); !ok {
		t.Error("seeding again did not put the password back")
	}
}

// TestDue checks that due dates given and taken off through the real client
// last.
func TestDue(t *testing.T) {
	c := fakeCache(t)
	ctx := context.Background()
	today := tasks.Destination{BoardID: "b-work", ListID: "l-today"}
	due := time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)
	if _, err := c.Add(ctx, "Water the plants", due, today); err != nil {
		t.Fatal(err)
	}
	for _, want := range []time.Time{due, due.Add(24 * time.Hour), {}} {
		cards, err := c.Cards(ctx, today)
		if err != nil {
			t.Fatal(err)
		}
		last := cards[len(cards)-1]
		if want != due {
			if err := c.SetDue(ctx, last, want); err != nil {
				t.Fatal(err)
			}
		}
		if d, err := c.Details(ctx, last.CardID); err != nil || !d.Due.Equal(want) {
			t.Errorf("due %v, %v; want %v", d.Due, err, want)
		}
	}
}

// TestReturn checks that a card goes back only from the list it was put on,
// to one still open, and if it is not completed.
func TestReturn(t *testing.T) {
	c := fakeCache(t)
	ctx := context.Background()
	today := tasks.Destination{BoardID: "b-work", ListID: "l-today"}
	errands := tasks.Destination{BoardID: "b-home", ListID: "l-errands"}
	cards, err := c.Cards(ctx, today)
	if err != nil {
		t.Fatal(err)
	}
	card := cards[0]
	try := func(id, from string, d tasks.Destination, moved bool) {
		t.Helper()
		why, err := c.Return(ctx, id, from, d)
		if err != nil || (why == "") != moved {
			t.Errorf("why %q, %v; want moved %v", why, err, moved)
		}
	}
	try(card.CardID, "l-week", errands, false)
	try(card.CardID, "l-today", tasks.Destination{BoardID: "b-home", ListID: "gone"}, false)
	try("no-such-card", "l-today", errands, false)
	try(card.CardID, "l-today", errands, true)
	cards, err = c.Cards(ctx, errands)
	if err != nil || cards[len(cards)-1].CardID != card.CardID {
		t.Errorf("not at the bottom of Errands: %q, %v", titles(cards), err)
	}
	if err := c.Archive(ctx, card); err != nil {
		t.Fatal(err)
	}
	try(card.CardID, "l-errands", today, false)
}
