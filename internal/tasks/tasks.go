// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package tasks reads a user's open tasks from Trello: the cards on the
// lists they chose, each list's cards tagged as they said. Nothing is kept
// on disk; the cards are cached in memory and fetched again in the
// background.
package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
)

// Destination is a Trello list tasks are read from and added to, with the
// tag its tasks are given. The IDs find it; the names are for showing.
type Destination struct {
	BoardID, Board string
	ListID, List   string
	Tag            string

	// Temporary is set for a list whose tasks moved to it go back at
	// midnight to where they were. The cache does nothing about it.
	Temporary bool
}

// String names d as "board / list", or by its list alone if its board has no
// name, as the tasklists' has not.
func (d Destination) String() string {
	if d.Board == "" {
		return d.List
	}
	return d.Board + " / " + d.List
}

// tags are the tags d's tasks are given: its tag, if it has one.
func (d Destination) tags() []string {
	if d.Tag == "" {
		return nil
	}
	return []string{d.Tag}
}

// Config is what a cache reads: the Trello credentials, and the lists its
// tasks come from, in order.
type Config struct {
	APIKey, Token string

	// BaseURL is the Trello API's address; "" for DefaultBaseURL.
	BaseURL string

	Lists []Destination
}

// Task is one open task: a card on one of the configured Trello lists.
type Task struct {
	// Entry is the tasklist entry the task is; nil for a card.
	Entry *tasklist.Entry

	// Number is the task's place in the list of tasks, from 1. It changes
	// as tasks are added and archived; CardID does not.
	Number int
	Title  string
	Tags   []string

	CardID string
	Dest   Destination

	// Due is when the task is due; zero for no due date, or for a card's
	// marked complete.
	Due time.Time

	// Notes are its card's notes, which only Find reads.
	Notes string

	// Back is the list the task goes back to at midnight; nil for none.
	// The cache does not know it.
	Back *Destination

	// Pos is the card's position on its list, as Trello orders them.
	Pos float64
}

// renumber numbers ts in order, from 1.
func renumber(ts []Task) {
	for i := range ts {
		ts[i].Number = i + 1
	}
}

// How long fetched tasks are used before they are fetched again, and how
// long after a failed fetch it is tried again.
const (
	cacheTTL   = 15 * time.Minute
	cacheRetry = time.Minute
	// fetchTimeout bounds one fetch of every list.
	fetchTimeout = time.Minute
)

// Snapshot is the tasks as last fetched, with any local changes since.
type Snapshot struct {
	Tasks []Task

	// Fetched is when the tasks were last fetched, zero if never.
	Fetched time.Time

	// Err is why the last fetch failed, nil if it worked. The tasks from
	// the fetch before are kept.
	Err error

	// Loading is set while the first fetch is under way, with nothing yet
	// to show.
	Loading bool
}

// Cache holds the tasks, fetching them from Trello in the background when
// those it has are older than cacheTTL, or have been changed by adding or
// archiving one; the tasks it has are used meanwhile. It is safe for
// concurrent use.
type Cache struct {
	loadConfig func() (Config, error)
	now        func() time.Time

	mu         sync.Mutex
	snap       Snapshot
	next       time.Time // when to fetch again
	refreshing bool
	fetched    chan struct{} // closed when the fetch under way ends

	// gen counts the local changes. A fetch begun before one may not
	// include it, so its result is thrown away and another begun.
	gen int

	fetches sync.WaitGroup // for tests to wait on
}

// NewCache returns a cache of the tasks config gives, which it calls at
// each fetch and change. Nothing is fetched until the first Snapshot.
func NewCache(config func() (Config, error)) *Cache {
	return &Cache{loadConfig: config, now: time.Now}
}

// Snapshot returns the tasks, beginning a fetch in the background if they
// are due one. A nil Cache has no tasks.
func (c *Cache) Snapshot() Snapshot {
	if c == nil {
		return Snapshot{Err: errors.New("no task source")}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maybeFetch()
	s := c.snap
	s.Tasks = slices.Clone(s.Tasks)
	s.Loading = c.refreshing && s.Fetched.IsZero()
	return s
}

// Wait begins a fetch if one is due, as Snapshot does, and waits until none
// is under way, or ctx is done, so that the next Snapshot is current. A
// fetch that fails is in the Snapshot, not returned.
func (c *Cache) Wait(ctx context.Context) error {
	for {
		c.mu.Lock()
		c.maybeFetch()
		refreshing, fetched := c.refreshing, c.fetched
		c.mu.Unlock()
		if !refreshing {
			return nil
		}
		select {
		case <-fetched:
		case <-ctx.Done():
			return fmt.Errorf("waiting for Trello: %w", ctx.Err())
		}
	}
}

// maybeFetch begins a fetch if one is due and none is under way. c.mu must
// be held.
func (c *Cache) maybeFetch() {
	if c.refreshing || c.now().Before(c.next) {
		return
	}
	c.refreshing, c.fetched = true, make(chan struct{})
	c.fetches.Add(1)
	go c.fetch(c.gen)
}

// fetch reads every configured list from Trello into the cache, unless a
// local change since gen has overtaken it.
func (c *Cache) fetch(gen int) {
	defer c.fetches.Done()
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()

	var ts []Task
	cfg, err := c.loadConfig()
	if err == nil {
		var client *trelloClient
		client, err = newTrelloClient(cfg)
		switch {
		case err != nil:
		case len(cfg.Lists) == 0:
			err = errors.New("no Trello lists are chosen")
		default:
			ts, err = fetchTasks(ctx, client, cfg.Lists)
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.refreshing = false
	defer close(c.fetched) // this fetch's: one begun below has its own
	now := c.now()
	switch {
	case gen != c.gen:
		c.next = time.Time{}
		c.maybeFetch()
	case err != nil:
		c.snap.Err, c.next = err, now.Add(cacheRetry)
	default:
		c.snap = Snapshot{Tasks: ts, Fetched: now}
		c.next = now.Add(cacheTTL)
	}
}

// changed records a local change to the tasks and begins fetching them
// again, to catch up with Trello. c.mu must be held.
func (c *Cache) changed() {
	renumber(c.snap.Tasks)
	c.gen++
	c.next = time.Time{}
	c.maybeFetch()
}

// Destinations are the Trello lists chosen, in order.
func (c *Cache) Destinations() ([]Destination, error) {
	cfg, err := c.loadConfig()
	return cfg.Lists, err
}

// Archive archives t: its card's due date is marked complete and the card
// archived. The task leaves the cache at once.
func (c *Cache) Archive(ctx context.Context, t Task) error {
	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return err
	}
	if err := client.closeCard(ctx, t.CardID); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.Tasks = slices.DeleteFunc(c.snap.Tasks, func(x Task) bool { return x.CardID == t.CardID })
	c.changed()
	return nil
}

// Boards are the open boards the Trello token can see, each with its open
// lists: where a task can be moved to.
func (c *Cache) Boards(ctx context.Context) ([]Board, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return nil, err
	}
	return Boards(ctx, cfg)
}

// Cards reads the open cards on d's list, which need not be one tasks are
// read from, as tasks numbered from 1, given d's tag. Nothing is cached.
func (c *Cache) Cards(ctx context.Context, d Destination) ([]Task, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return nil, err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return nil, err
	}
	return fetchTasks(ctx, client, []Destination{d})
}

// Placed is an open card, and the list it is on.
type Placed struct {
	CardID string
	On     Destination

	// Active is when it was last changed, such as by being moved.
	Active time.Time
}

// Everywhere reads every open card on every open list of the boards the
// user's token can see, a request for each board, and the IDs of those
// lists. A card on a list tasks are read from has that list as configured.
// Nothing is cached.
func (c *Cache) Everywhere(ctx context.Context) ([]Placed, map[string]bool, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return nil, nil, err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	boards, err := Boards(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	var out []Placed
	open := map[string]bool{}
	for _, b := range boards {
		on := map[string]Destination{}
		for _, l := range b.Lists {
			d := Destination{BoardID: b.ID, Board: b.Name, ListID: l.ID, List: l.Name}
			if i := slices.IndexFunc(cfg.Lists, func(x Destination) bool { return x.ListID == l.ID }); i >= 0 {
				d.Tag, d.Temporary = cfg.Lists[i].Tag, cfg.Lists[i].Temporary
			}
			on[l.ID], open[l.ID] = d, true
		}
		cards, err := client.get(ctx, "1/boards/"+url.PathEscape(b.ID)+"/cards", "idList,closed,dateLastActivity")
		if err != nil {
			return nil, nil, fmt.Errorf("the board %s: %w", b.Name, err)
		}
		for _, card := range cards {
			if d, ok := on[card.IDList]; ok && !card.Closed {
				out = append(out, Placed{CardID: card.ID, On: d, Active: card.Active})
			}
		}
	}
	return out, open, nil
}

// Details reads a card's details, to look at. Nothing is cached.
func (c *Cache) Details(ctx context.Context, cardID string) (Details, error) {
	client, err := c.client()
	if err != nil {
		return Details{}, err
	}
	return client.cardDetails(ctx, cardID)
}

// Move moves t's card to the bottom of d's list, which need not be one its
// tasks are read from. In the cache, t goes after the other tasks of d's
// list if it is one of those, with its tag, and otherwise leaves.
func (c *Cache) Move(ctx context.Context, t Task, d Destination) error {
	cfg, err := c.loadConfig()
	if err != nil {
		return err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return err
	}
	if err := client.moveCard(ctx, t.CardID, d.BoardID, d.ListID); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.Tasks = slices.DeleteFunc(c.snap.Tasks, func(x Task) bool { return x.CardID == t.CardID })
	order := slices.IndexFunc(cfg.Lists, func(l Destination) bool { return l.ListID == d.ListID })
	if order >= 0 {
		shown := cfg.Lists[order]
		t.Dest, t.Tags = shown, shown.tags()
		c.snap.Tasks = slices.Insert(c.snap.Tasks, c.after(cfg.Lists, order), t)
	}
	c.changed()
	return nil
}

// Find is the card with ID cardID, if it is still open, and still on the
// list with ID from. If not, why says why.
func (c *Cache) Find(ctx context.Context, cardID, from string) (t Task, why string, err error) {
	client, err := c.client()
	if err != nil {
		return Task{}, "", err
	}
	card, err := client.card(ctx, cardID)
	switch {
	case errors.Is(err, errNotFound):
		return Task{}, "it is no longer there", nil
	case err != nil:
		return Task{}, "", err
	case card.Closed:
		return Task{}, "it is completed", nil
	case card.IDList != from:
		return Task{}, "it has been moved since", nil
	}
	t = Task{Title: card.Name, CardID: cardID, Notes: card.Desc}
	if !card.DueComplete {
		t.Due = card.Due
	}
	return t, "", nil
}

// Return moves the card with ID cardID to the bottom of d's list, if Find
// finds it on the list with ID from, and d's list is still open. If not, it
// is left alone, and why says why.
func (c *Cache) Return(ctx context.Context, cardID, from string, d Destination) (why string, err error) {
	t, why, err := c.Find(ctx, cardID, from)
	if why != "" || err != nil {
		return why, err
	}
	boards, err := c.Boards(ctx)
	if err != nil {
		return "", err
	}
	if !IsOpen(boards, d) {
		return "that list is no longer open", nil
	}
	return "", c.Move(ctx, t, d)
}

// IsOpen reports whether d is one of boards' lists.
func IsOpen(boards []Board, d Destination) bool {
	return slices.ContainsFunc(boards, func(b Board) bool {
		return b.ID == d.BoardID && slices.ContainsFunc(b.Lists, func(l List) bool { return l.ID == d.ListID })
	})
}

// Shelve archives t's card as it is, unlike Archive, as its task is not
// finished, but kept somewhere else. The task leaves the cache at once.
func (c *Cache) Shelve(ctx context.Context, t Task) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	if err := client.shelveCard(ctx, t.CardID); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.Tasks = slices.DeleteFunc(c.snap.Tasks, func(x Task) bool { return x.CardID == t.CardID })
	c.changed()
	return nil
}

// Place puts a task titled title, due at due (zero for no due date), at the
// bottom of d's list, returning its card's ID: the card with ID cardID,
// shelved before, with all it holds, or with "", or if that is gone, a new
// one. A card due the same day keeps its time of day, and with no due date
// given, one marked complete keeps its own. Its notes are changed to notes,
// or with nil left alone.
func (c *Cache) Place(ctx context.Context, cardID, title string, notes *string, due time.Time, d Destination) (string, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return "", err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return "", err
	}
	if cardID != "" {
		card, err := client.card(ctx, cardID)
		switch {
		case errors.Is(err, errNotFound):
			cardID = ""
		case err != nil:
			return "", err
		default:
			setDue := false
			switch {
			case due.IsZero():
				setDue = !card.Due.IsZero() && !card.DueComplete
			case card.DueComplete || card.Due.In(due.Location()).Format(time.DateOnly) != due.Format(time.DateOnly):
				setDue = true
			default:
				due = card.Due
			}
			// Before it is moved, so that if they are refused, nothing is.
			if notes != nil {
				if err := client.setCardNotes(ctx, cardID, card.Desc, *notes); err != nil {
					return "", err
				}
			}
			if err := client.reopenCard(ctx, cardID, title, setDue, due, d); err != nil {
				return "", err
			}
		}
	}
	if cardID == "" {
		text := ""
		if notes != nil {
			text = *notes
		}
		if cardID, err = client.createCard(ctx, d.ListID, title, text, due); err != nil {
			return "", err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.added(cfg, Task{Title: title, CardID: cardID, Due: due}, d)
	return cardID, nil
}

// added puts t, added to the bottom of d's list, in the cache, if that is
// one of the lists tasks are read from, returning its number, or 0 if not.
// c.mu must be held.
func (c *Cache) added(cfg Config, t Task, d Destination) int {
	defer c.changed()
	order := slices.IndexFunc(cfg.Lists, func(l Destination) bool { return l.ListID == d.ListID })
	if order < 0 {
		return 0
	}
	at := c.after(cfg.Lists, order)
	t.Dest, t.Tags = cfg.Lists[order], cfg.Lists[order].tags()
	c.snap.Tasks = slices.Insert(c.snap.Tasks, at, t)
	return at + 1
}

// after is where a task added to the bottom of lists[order] goes among the
// cached tasks: after the last of that list's, or of a list before it.
// c.mu must be held.
func (c *Cache) after(lists []Destination, order int) int {
	at := 0
	for i, t := range c.snap.Tasks {
		if slices.Index(lists, t.Dest) <= order {
			at = i + 1
		}
	}
	return at
}

// Add adds a task titled title, due at due (zero for no due date), as a
// card at the bottom of d's list, returning its number. If d is one of the lists tasks are read from, the
// task joins the cache at once, after the others on its list; if not, the
// number is 0.
func (c *Cache) Add(ctx context.Context, title string, due time.Time, d Destination) (int, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return 0, err
	}
	client, err := newTrelloClient(cfg)
	if err != nil {
		return 0, err
	}
	cardID, err := client.createCard(ctx, d.ListID, title, "", due)
	if err != nil {
		return 0, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.added(cfg, Task{Title: title, CardID: cardID, Due: due}, d), nil
}

// Rename renames t's card title. In the cache, t takes the title at once.
func (c *Cache) Rename(ctx context.Context, t Task, title string) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	if err := client.renameCard(ctx, t.CardID, title); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.snap.Tasks {
		if c.snap.Tasks[i].CardID == t.CardID {
			c.snap.Tasks[i].Title = title
		}
	}
	c.changed()
	return nil
}

// SetDue makes t's card due at due, not yet complete, or with due zero,
// takes its due date off. In the cache, t takes it at once.
func (c *Cache) SetDue(ctx context.Context, t Task, due time.Time) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	if err := client.setCardDue(ctx, t.CardID, due); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.snap.Tasks {
		if c.snap.Tasks[i].CardID == t.CardID {
			c.snap.Tasks[i].Due = due
		}
	}
	c.changed()
	return nil
}

// SetNotes changes the notes of t's card, if they are still was, or
// whatever they are if was is nil. If they are not, the error is
// tasklist.ErrNotesChanged.
func (c *Cache) SetNotes(ctx context.Context, t Task, was *string, notes string) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	card, err := client.card(ctx, t.CardID)
	if err != nil {
		return err
	}
	if was != nil && card.Desc != *was {
		return tasklist.ErrNotesChanged
	}
	return client.setCardNotes(ctx, t.CardID, card.Desc, notes)
}

// Reposition moves t's card within its list to pos: "top", "bottom", or a
// position as Trello numbers them. In the cache, t takes its new place
// among its list's tasks at once.
func (c *Cache) Reposition(ctx context.Context, t Task, pos string) error {
	client, err := c.client()
	if err != nil {
		return err
	}
	at, err := client.positionCard(ctx, t.CardID, pos)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg, _ := c.loadConfig()
	for i := range c.snap.Tasks {
		if c.snap.Tasks[i].CardID == t.CardID {
			c.snap.Tasks[i].Pos = at
		}
	}
	order := func(t Task) int {
		return slices.IndexFunc(cfg.Lists, func(l Destination) bool { return l.ListID == t.Dest.ListID })
	}
	slices.SortStableFunc(c.snap.Tasks, func(a, b Task) int {
		if oa, ob := order(a), order(b); oa != ob {
			return oa - ob
		}
		return cmp.Compare(a.Pos, b.Pos)
	})
	c.changed()
	return nil
}

// client is a Trello client for the configuration as it is now.
func (c *Cache) client() (*trelloClient, error) {
	cfg, err := c.loadConfig()
	if err != nil {
		return nil, err
	}
	return newTrelloClient(cfg)
}

// Pool keeps a Cache for each of a set of task sources, by key. A key should
// change whenever the source would: the cache under the old one is dropped
// once unused for an hour. It is safe for concurrent use.
type Pool struct {
	mu      sync.Mutex
	entries map[string]*poolEntry
}

type poolEntry struct {
	cache    *Cache
	lastUsed time.Time
}

// poolIdle is how long a cache unused stays in a Pool.
const poolIdle = time.Hour

// NewPool returns an empty pool.
func NewPool() *Pool {
	return &Pool{entries: map[string]*poolEntry{}}
}

// Get returns the cache for key, making one over config if there is none.
func (p *Pool) Get(key string, config func() (Config, error)) *Cache {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for k, e := range p.entries {
		if k != key && now.Sub(e.lastUsed) > poolIdle {
			delete(p.entries, k)
		}
	}
	e, ok := p.entries[key]
	if !ok {
		e = &poolEntry{cache: NewCache(config)}
		p.entries[key] = e
	}
	e.lastUsed = now
	return e.cache
}
