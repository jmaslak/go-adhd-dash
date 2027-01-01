// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"slices"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/agenda"
	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/busy"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/timers"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/weather"
)

// Config holds what every session shares.
type Config struct {
	// TaskPool keeps each user's tasks, from their Trello lists, while in
	// use; nil for no tasks.
	TaskPool *tasks.Pool

	// TrelloBaseURL is the Trello API's address; "" for Trello's own.
	// Tests replace it.
	TrelloBaseURL string

	// Busy supplies the busy light's status; nil for none.
	Busy busy.Source

	// BusyKeys sets the busy light by hand, for the users who control it
	// (see users.User.Flag): b busy, g green, o off; nil for none.
	BusyKeys interface{ Key(rune) error }

	// Personal keeps the busy state of each user who does not control the
	// light, from their own calendar and keys, shown to them in its place;
	// nil for none, when they see the light's.
	Personal *busy.Personal

	// Agenda is a calendar shown to every user, for trying the dashboard
	// without Google (-agenda-file); nil normally, when each user sees
	// their own Google calendars', kept in Agendas.
	Agenda *agenda.Cache

	// Agendas keeps each user's Google calendars' agenda while in use; nil
	// for no Google calendars.
	Agendas *agenda.Pool

	// Checklists keeps the checklists.
	Checklists *checklist.Store

	// Timers keeps each user's timer, shown in all their sessions; nil for
	// each session to have its own.
	Timers *timers.Store

	// Recurring keeps each user's recurring tasks; nil for none.
	Recurring *recurring.Store

	// Tasklists keeps each user's own lists of one-time tasks; nil for none.
	Tasklists *tasklist.Store

	// Returns keeps which Trello cards go back to another list at midnight;
	// nil for none. RunReturns moves them.
	Returns *returns.Store

	// Shutdown stops the server from the admin menu; nil when it cannot be
	// stopped from there.
	Shutdown *Shutdown

	// Backup backs up the users and checklists from the admin menu,
	// returning the archive made; nil when it cannot.
	Backup func() (string, error)

	// Users keeps the user database; nil for none.
	Users *users.Store

	// Audit is the audit log of logins, logouts and disconnections; nil
	// for none.
	Audit *audit.Log

	// Chat holds the chat's messages; nil for no chat.
	Chat *Chat

	// Activity tracks what each session is doing, for the activity viewer;
	// nil to not track it.
	Activity *Activity

	// Viewers tracks which checklist each session has open; nil to not
	// count them.
	Viewers *Viewers

	// Limits caps the connections open at once; nil for no caps.
	Limits *ConnLimiter

	// LoginTimeout is how long the login screen waits; zero for
	// defaultLoginTimeout.
	LoginTimeout time.Duration

	// Refresh is how often an idle screen that redraws itself is redrawn;
	// zero for every second.
	Refresh time.Duration

	// HTTPListen is where the web pages are served over HTTP, for the
	// admin to see, such as "http://localhost:3280"; "" when they are not.
	HTTPListen string

	// TLS is the server's TLS, its domain set on the admin menu; nil when
	// it cannot be.
	TLS TLSControl

	// Web3270 is the web terminal, enabled on the admin menu; nil when it
	// cannot be.
	Web3270 Web3270Control

	// Weather keeps the forecasts the weather screen shows, and looks up
	// the locations typed on the preferences screen; nil for no weather.
	Weather *weather.Cache

	// PurpleAir keeps the readings of users' own PurpleAir sensors, shown
	// as the air quality now; nil for none.
	PurpleAir *weather.PurpleAirCache

	// AgendaRefresh is how long the calendar screen reuses a month it has
	// read before reading it again.
	AgendaRefresh time.Duration
}

// controlsLight reports whether u controls the busy light, and so can set it
// by hand: a user marked so.
func controlsLight(u *users.User) bool {
	return u != nil && u.Flag
}

// lightFor is the busy state u sees and sets: the light, for a user who
// controls it, by their entry as it is now; else their own (see Personal).
// Either is nil for none.
func (cfg Config) lightFor(u *users.User) (busy.Source, interface{ Key(rune) error }) {
	if u != nil && cfg.Users != nil {
		if list, _, err := cfg.Users.Load(); err == nil {
			if i := slices.IndexFunc(list, func(x users.User) bool { return x.ID == u.ID }); i >= 0 {
				u = &list[i]
			}
		}
	}
	if !controlsLight(u) && cfg.Personal != nil {
		p := cfg.Personal.For(u.ID)
		return p, p
	}
	if cfg.Busy == nil || cfg.BusyKeys == nil {
		return cfg.Busy, nil
	}
	return cfg.Busy, cfg.BusyKeys
}

// purpleAirFor is u's own PurpleAir sensor's reading, nil with none: no
// user, no sensor set, or no PurpleAir.
func (cfg Config) purpleAirFor(u *users.User) *weather.PurpleAirSnapshot {
	if u == nil || cfg.PurpleAir == nil {
		return nil
	}
	s, ok := purpleAirOf(cfg.Users, u.ID)
	if !ok {
		return nil
	}
	snap := cfg.PurpleAir.Snapshot(s)
	return &snap
}

// UserMeetings are the meetings on the calendar of the user with id, by the
// agenda's rules (no all-day or out-of-office events), for their busy state.
func (cfg Config) UserMeetings(id int) []agenda.Event {
	if cfg.Users == nil {
		return nil
	}
	c := cfg.agendaFor(&users.User{ID: id})
	if c == nil {
		return nil
	}
	var out []agenda.Event
	for _, e := range c.Snapshot().Events {
		if isMeeting(e) {
			out = append(out, e)
		}
	}
	return out
}

// FlagEvents are the meetings that light the busy light, and how many users
// control it: those marked so, with each one's calendar's meetings, by the
// agenda's rules (no all-day or out-of-office events). Reading them keeps
// their calendars' agendas refreshing, whether or not anyone is looking.
func (cfg Config) FlagEvents() (meetings []agenda.Event, controllers int) {
	if cfg.Users == nil {
		return nil, 0
	}
	list, _, err := cfg.Users.Load()
	if err != nil {
		return nil, 0
	}
	for _, u := range list {
		if !u.Flag || u.Restricted {
			continue
		}
		controllers++
		meetings = append(meetings, cfg.UserMeetings(u.ID)...)
	}
	return meetings, controllers
}
