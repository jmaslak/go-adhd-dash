// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package faketrello is a stand-in for the Trello API, holding a few boards
// of made-up cards in memory, so that the dashboard's task screens can be
// tried out without a Trello account. It answers only the calls
// internal/tasks makes, and only for Key and Token. Changes made through it
// (cards added, moved, renamed, reordered or completed) last until it
// stops.
package faketrello

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// Key and Token are the only credentials the fake accepts: the API key set
// as the Trello client, and the token the seeded user is linked with.
const (
	Key      = "fake-trello-key"
	Token    = "fake-trello-token"
	Username = "faketrello" // the Trello user name the token is for
)

// board is a board and its lists, in order.
type board struct {
	id, name string
	lists    []list
}

// list is one list on a board.
type list struct {
	id, name string
}

// card is one card: what the task screens list, and what its details
// screen shows.
type card struct {
	id, name, list string
	pos            float64
	closed         bool
	dueComplete    bool
	desc           string
	due            time.Time // zero for none
	active         time.Time // when it was last changed
	labels         []string
	checklists     []checklist
	comments       []comment // newest first
}

// checklist is one of a card's checklists.
type checklist struct {
	name  string
	items []checkItem
}

// checkItem is one item of a checklist.
type checkItem struct {
	name string
	done bool
}

// comment is a comment on a card.
type comment struct {
	author string
	ago    time.Duration // before the fake started
	text   string
}

// Server is the fake Trello API, an http.Handler. Its zero value is not
// usable; New makes one.
type Server struct {
	mu      sync.Mutex
	boards  []board
	cards   []*card
	nextID  int
	started time.Time

	// Now is the time, time.Now unless a test sets it.
	Now func() time.Time

	// Log, if set, is called with each request, its method and path.
	Log func(format string, args ...any)
}

// Linked is a list the seeded user's tasks come from, with its tag.
type Linked struct {
	BoardID, ListID, Tag string
}

// LinkedLists are the lists Seed links the user to; the rest are only
// seen through the task screen's PF9.
var LinkedLists = []Linked{
	{"b-work", "l-today", "today"},
	{"b-work", "l-week", "week"},
	{"b-home", "l-inbox", "home"},
}

// New makes a fake with its boards and cards, the due dates on them
// counted from now.
func New(now time.Time) *Server {
	s := &Server{started: now, nextID: 1, Now: func() time.Time { return now }}
	defer func() { s.Now = time.Now }() // the cards made here are as old as the fake
	s.boards = []board{
		{"b-work", "Work", []list{{"l-today", "Today"}, {"l-week", "This week"}, {"l-waiting", "Waiting on"}}},
		{"b-home", "Home", []list{{"l-inbox", "Inbox"}, {"l-errands", "Errands"}}},
		{"b-someday", "Someday", []list{{"l-ideas", "Ideas"}}},
	}
	add := func(listID string, names ...string) {
		for _, n := range names {
			s.addCard(listID, n)
		}
	}
	add("l-today",
		"Reply to Dana's email about the budget",
		"Finish the quarterly report draft",
		"Call the bank about the wire transfer",
		"Review the pull request for login timeouts",
		"Book the conference room for Thursday",
		"Send the report to the team",
		"Update the on-call schedule",
		"Email the vendor about the invoice",
		"Fix the flaky backup test",
		"Prepare slides for the standup demo",
		"Renew the TLS certificate",
		"Read the security review notes",
	)
	add("l-week",
		"Plan the team offsite",
		"Write the design doc for recurring tasks",
		"Call the recruiter back",
		"Clean up old Trello cards",
		"Expense the conference travel",
		"Schedule one-on-ones for next month",
		"Email the landlord about the lease",
		"Draft the hiring plan",
		"Test the new Stream Deck buttons",
		"Order a new keyboard",
	)
	add("l-waiting",
		"Legal sign-off on the contract",
		"IT to replace the laptop battery",
		"Dana's numbers for the report",
	)
	add("l-inbox",
		"Pay the electric bill",
		"Call the dentist to reschedule",
		"Email the school about the field trip",
		"Fix the leaky kitchen faucet",
		"Return the library books",
		"Sort the recycling",
	)
	add("l-errands",
		"Pick up the dry cleaning",
		"Buy groceries for the week",
		"Drop off the package at the post office",
		"Get the car's oil changed",
	)
	add("l-ideas",
		"Learn to bake sourdough",
		"Build a 3270 game",
		"Plant a vegetable garden",
		"Write a blog post about TN3270",
		"Take a pottery class",
	)

	// A few cards with details, for the details screen.
	report := s.cards[1]
	report.desc = "Covers Q3. Dana is sending the numbers.\nDue to the director by Friday."
	report.due = now.Add(48 * time.Hour).Truncate(time.Hour)
	report.labels = []string{"urgent", "writing"}
	report.checklists = []checklist{{"Sections", []checkItem{
		{"Summary", true}, {"Numbers", false}, {"Risks", false},
	}}}
	report.comments = []comment{
		{"Dana Smith", 2 * time.Hour, "Numbers by Wednesday, promise."},
		{"Pat Lee", 26 * time.Hour, "Use last quarter's template."},
	}
	bank := s.cards[2]
	bank.due = now.Add(-24 * time.Hour).Truncate(time.Hour)
	bank.labels = []string{"money"}
	bill := s.cards[25]
	bill.desc = "Account number is on the paper bill."
	bill.due = now.Add(-72 * time.Hour).Truncate(time.Hour)
	bill.dueComplete = true
	return s
}

// addCard adds a card named name at the bottom of listID, returning it.
// The caller holds s.mu, or s is not yet shared.
func (s *Server) addCard(listID, name string) *card {
	c := &card{id: fmt.Sprintf("card-%d", s.nextID), name: name, list: listID, pos: s.edge(listID, false) + 16384, active: s.Now()}
	s.nextID++
	s.cards = append(s.cards, c)
	return c
}

// edge is the lowest (top) or highest position of the open cards on
// listID, 0 with none.
func (s *Server) edge(listID string, top bool) float64 {
	var out float64
	found := false
	for _, c := range s.cards {
		if c.list != listID || c.closed {
			continue
		}
		if !found || top && c.pos < out || !top && c.pos > out {
			out, found = c.pos, true
		}
	}
	return out
}

// boardOf is the ID of the board listID is on, "" for none.
func (s *Server) boardOf(listID string) string {
	for _, b := range s.boards {
		for _, l := range b.lists {
			if l.id == listID {
				return b.id
			}
		}
	}
	return ""
}

// find is the card with id, nil for none.
func (s *Server) find(id string) *card {
	for _, c := range s.cards {
		if c.id == id {
			return c
		}
	}
	return nil
}

// wireCard is a card as the list, add and change calls give it.
type wireCard struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	IDList string  `json:"idList"`
	Pos    float64 `json:"pos"`
	Closed bool    `json:"closed"`

	Due         *time.Time `json:"due"` // null for none
	DueComplete bool       `json:"dueComplete"`

	DateLastActivity time.Time `json:"dateLastActivity"`
	Desc             string    `json:"desc"`
}

func (c *card) wire() wireCard {
	w := wireCard{ID: c.id, Name: c.name, IDList: c.list, Pos: c.pos, Closed: c.closed, DueComplete: c.dueComplete, DateLastActivity: c.active.UTC(), Desc: c.desc}
	if due := c.due.UTC(); !c.due.IsZero() {
		w.Due = &due
	}
	return w
}

// parseDue is the due date sent as s: zero, for none, if it is empty.
func parseDue(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, s)
}

// ServeHTTP answers one API call.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Log != nil {
		s.Log("%s %s", r.Method, r.URL.Path)
	}
	q := r.URL.Query()
	if q.Get("key") != Key || q.Get("token") != Token {
		http.Error(w, "invalid key or token", http.StatusUnauthorized)
		return
	}
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	notFound := func() { http.Error(w, "The requested resource was not found.", http.StatusNotFound) }

	s.mu.Lock()
	defer s.mu.Unlock()
	p := r.URL.Path
	switch {
	case r.Method == http.MethodGet && p == "/1/members/me/boards":
		type wireList struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		type wireBoard struct {
			ID    string     `json:"id"`
			Name  string     `json:"name"`
			Lists []wireList `json:"lists"`
		}
		out := []wireBoard{}
		for _, b := range s.boards {
			wb := wireBoard{ID: b.id, Name: b.name, Lists: []wireList{}}
			for _, l := range b.lists {
				wb.Lists = append(wb.Lists, wireList{l.id, l.name})
			}
			out = append(out, wb)
		}
		reply(out)

	case r.Method == http.MethodGet && p == "/1/members/me":
		reply(map[string]string{"id": "member-1", "username": Username})

	case r.Method == http.MethodDelete && strings.HasPrefix(p, "/1/tokens/"):
		reply(map[string]any{})

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/1/lists/") && strings.HasSuffix(p, "/cards"):
		listID := strings.TrimSuffix(strings.TrimPrefix(p, "/1/lists/"), "/cards")
		if s.boardOf(listID) == "" {
			notFound()
			return
		}
		out := []wireCard{}
		for _, c := range s.cards {
			if c.list == listID && !c.closed {
				out = append(out, c.wire())
			}
		}
		slices.SortStableFunc(out, func(a, b wireCard) int {
			switch {
			case a.Pos < b.Pos:
				return -1
			case a.Pos > b.Pos:
				return 1
			}
			return 0
		})
		reply(out)

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/1/boards/") && strings.HasSuffix(p, "/cards"):
		boardID := strings.TrimSuffix(strings.TrimPrefix(p, "/1/boards/"), "/cards")
		if !slices.ContainsFunc(s.boards, func(b board) bool { return b.id == boardID }) {
			notFound()
			return
		}
		out := []wireCard{}
		for _, c := range s.cards {
			if s.boardOf(c.list) == boardID && !c.closed {
				out = append(out, c.wire())
			}
		}
		reply(out)

	case r.Method == http.MethodPost && p == "/1/cards":
		listID, name := q.Get("idList"), q.Get("name")
		if s.boardOf(listID) == "" || name == "" {
			http.Error(w, "invalid value for idList or name", http.StatusBadRequest)
			return
		}
		due, err := parseDue(q.Get("due"))
		if err != nil {
			http.Error(w, "invalid value for due", http.StatusBadRequest)
			return
		}
		c := s.addCard(listID, name)
		c.due, c.desc = due, r.PostFormValue("desc")
		reply(c.wire())

	case r.Method == http.MethodPut && strings.HasPrefix(p, "/1/cards/"):
		c := s.find(strings.TrimPrefix(p, "/1/cards/"))
		if c == nil {
			notFound()
			return
		}
		if listID := q.Get("idList"); listID != "" {
			b := s.boardOf(listID)
			if b == "" || q.Has("idBoard") && q.Get("idBoard") != b {
				http.Error(w, "invalid value for idList", http.StatusBadRequest)
				return
			}
			c.list = listID
		}
		if q.Has("name") {
			if q.Get("name") == "" {
				http.Error(w, "invalid value for name", http.StatusBadRequest)
				return
			}
			c.name = q.Get("name")
		}
		switch pos := q.Get("pos"); pos {
		case "":
		case "top":
			if top := s.edge(c.list, true); top > 0 {
				c.pos = top / 2
			} else {
				c.pos = top - 16384
			}
		case "bottom":
			c.pos = s.edge(c.list, false) + 16384
		default:
			f, err := strconv.ParseFloat(pos, 64)
			if err != nil {
				http.Error(w, "invalid value for pos", http.StatusBadRequest)
				return
			}
			c.pos = f
		}
		// Notes are sent as a form, the rest in the address.
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		if r.PostForm.Has("desc") {
			c.desc = r.PostForm.Get("desc")
		}
		if q.Has("closed") {
			c.closed = q.Get("closed") == "true"
		}
		if q.Has("due") {
			due, err := parseDue(q.Get("due"))
			if err != nil {
				http.Error(w, "invalid value for due", http.StatusBadRequest)
				return
			}
			c.due = due
		}
		if q.Has("dueComplete") {
			c.dueComplete = q.Get("dueComplete") == "true"
		}
		c.active = s.Now()
		reply(c.wire())

	case r.Method == http.MethodGet && strings.HasPrefix(p, "/1/cards/"):
		c := s.find(strings.TrimPrefix(p, "/1/cards/"))
		if c == nil {
			notFound()
			return
		}
		reply(s.details(c))

	default:
		notFound()
	}
}

// details is c as 1/cards/{id} gives it, with its checklists and comments.
func (s *Server) details(c *card) map[string]any {
	out := map[string]any{
		"id": c.id, "name": c.name, "desc": c.desc, "dueComplete": c.dueComplete,
		"idList": c.list, "closed": c.closed,
	}
	if !c.due.IsZero() {
		out["due"] = c.due.UTC().Format(time.RFC3339)
	}
	labels := []map[string]string{}
	for _, l := range c.labels {
		labels = append(labels, map[string]string{"name": l, "color": "green"})
	}
	out["labels"] = labels
	checklists := []map[string]any{}
	for i, cl := range c.checklists {
		items := []map[string]any{}
		for j, it := range cl.items {
			state := "incomplete"
			if it.done {
				state = "complete"
			}
			items = append(items, map[string]any{"name": it.name, "state": state, "pos": j + 1})
		}
		checklists = append(checklists, map[string]any{"name": cl.name, "pos": i + 1, "checkItems": items})
	}
	out["checklists"] = checklists
	actions := []map[string]any{}
	for _, cm := range c.comments {
		actions = append(actions, map[string]any{
			"type": "commentCard",
			"date": s.started.Add(-cm.ago).UTC().Format(time.RFC3339),
			"data": map[string]string{"text": cm.text},
			"memberCreator": map[string]string{
				"fullName": cm.author, "username": strings.ToLower(strings.ReplaceAll(cm.author, " ", "")),
			},
		})
	}
	out["actions"] = actions
	return out
}

// Seed makes the users file at path ready to try the fake with: the Trello
// API key set to Key, and a user called name, with password, an admin,
// linked to the fake with Token and LinkedLists. A file not there yet is
// made, with its first user (admin, password admin) as usual. Run again on
// the same file, it sets the same again, so that a password or link changed
// while trying things out is put back.
func Seed(ctx context.Context, path, name, password string) error {
	store := users.NewStore(path)
	if _, _, err := store.Load(); err != nil {
		return err
	}
	if err := store.SetTrelloClient(&users.TrelloClient{APIKey: Key}); err != nil {
		return err
	}
	hash, err := users.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	link := &users.TrelloLink{APIKey: Key, Token: Token, Username: Username}
	f := New(time.Now())
	for _, l := range LinkedLists {
		for _, b := range f.boards {
			for _, bl := range b.lists {
				if b.id == l.BoardID && bl.id == l.ListID {
					link.Lists = append(link.Lists, users.TrelloList{BoardID: b.id, Board: b.name, ListID: bl.id, List: bl.name, Tag: l.Tag})
				}
			}
		}
	}
	return store.Update(func(list *[]users.User, nextID func() int) error {
		i := slices.IndexFunc(*list, func(u users.User) bool { return strings.EqualFold(u.Name, name) })
		if i < 0 {
			*list = append(*list, users.User{ID: nextID(), Name: name})
			i = len(*list) - 1
		}
		u := &(*list)[i]
		u.Password, u.Admin, u.Restricted, u.NewUser, u.Trello = hash, true, false, false, link
		return nil
	})
}
