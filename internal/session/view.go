// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/agenda"
	"github.com/jmaslak/go-adhd-dash/internal/busy"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/timers"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/weather"
)

// view is everything one redraw shows, gathered up front so that building
// the screen is a pure function.
type view struct {
	Now time.Time

	// BusyKeys is whether the busy keys are offered, and Message what the
	// last key reported; they are the session's, not gathered from a
	// source.
	BusyKeys bool
	Message  string

	BusyEnabled bool
	Busy        busy.Status

	AgendaEnabled bool
	Agenda        agenda.Snapshot

	// TasksEnabled is whether the user has Trello lists linked; without,
	// nothing of Trello is shown.
	TasksEnabled bool

	// Tasks are those the dashboard shows: the Trello tasks, then those on
	// the user's tasklists. TasksErr is why the last fetch of the Trello
	// ones failed, TasksFetched when they were last fetched (zero if
	// never: with TasksErr, there are none), and TasksLoading whether the
	// first fetch is still under way.
	Tasks        []tasks.Task
	TasksErr     error
	TasksFetched time.Time
	TasksLoading bool

	// TasklistsErr is why the tasklists could not be read.
	TasklistsErr error

	Checklists    []checklist.Checklist
	ChecklistsErr error

	// Recurring are the user's recurring tasks, of which those due are
	// shown; RecurringErr is why they could not be read.
	Recurring    []recurring.Task
	RecurringErr error

	// Timer is the user's timer, if HasTimer; TimerErr is why it could not
	// be read. NoFlash is the user's preference for avoiding flashing,
	// which its line, once its time is up, otherwise does; it is the
	// session's, not gathered.
	Timer    timers.Timer
	HasTimer bool
	TimerErr error
	NoFlash  bool

	// Weather is the forecast for the hour under way at the user's weather
	// location, shown in the title row, in imperial units if Imperial (see
	// imperialFor); nil while there is none to show.
	Weather  *weather.Hour
	Imperial bool
}

// gather reads the current state of every source: the agenda from
// agendaCache, the tasks from taskCache and the busy state from light, nil
// for none, and the checklists and timer owner's: none for owner zero, no
// one. Times are given in now's time zone.
func gather(cfg Config, now time.Time, agendaCache *agenda.Cache, taskCache *tasks.Cache, owner int, light busy.Source) view {
	v := view{Now: now}
	if light != nil {
		v.Busy = light.Status()
		v.BusyEnabled = v.Busy.Enabled
	}
	if agendaCache != nil {
		v.AgendaEnabled = true
		v.Agenda = agendaCache.Snapshot().In(now.Location())
	}

	if cfg.Checklists != nil && owner != 0 {
		v.Checklists, v.ChecklistsErr = cfg.Checklists.Load()
		v.Checklists = checklist.Owned(v.Checklists, owner)
	}
	if cfg.Timers != nil && owner != 0 {
		v.Timer, v.HasTimer, v.TimerErr = cfg.Timers.Get(owner)
	}
	if cfg.Recurring != nil && owner != 0 {
		v.Recurring, v.RecurringErr = cfg.Recurring.List(owner)
	}
	// From the weather screen's forecast, so that the dashboard costs
	// Open-Meteo nothing more: a failed read keeps the hours read before.
	if cfg.Weather != nil {
		prefs := prefsOf(cfg.Users, owner)
		v.Imperial = imperialFor(prefs)
		snap := cfg.Weather.Snapshot(placeOf(prefs), v.Imperial)
		if hours := snap.Next(now, 1); len(hours) == 1 {
			// The air quality measured, if there is any, over that forecast.
			h := hours[0]
			h.AQI, _, h.HasAQI = aqiNow(snap, cfg.purpleAirFor(&users.User{ID: owner}), now)
			v.Weather = &h
		}
	}

	if taskCache != nil {
		snap := taskCache.Snapshot()
		v.TasksEnabled = true
		v.Tasks, v.TasksErr, v.TasksFetched, v.TasksLoading = snap.Tasks, snap.Err, snap.Fetched.In(now.Location()), snap.Loading
	}
	if cfg.Tasklists != nil && owner != 0 {
		v.Tasks, v.TasklistsErr = withEntries(cfg.Tasklists, owner, v.Tasks, now.Location())
	}
	return v
}
