// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"slices"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// A Trello card or a task on a tasklist can have a due date, typed as
// yyyy-mm-dd. It is due by the end of that day in the user's time zone, at
// endOfDay: a card has a time as well as a date at Trello, and one given a
// time there keeps it, and is shown with it.
const (
	endOfDay = 23*60 + 59 // minutes after midnight
	dueLabel = "Due   ===>"
	dueWidth = 10
	dueHint  = "yyyy-mm-dd, or blank for no due date"
)

// parseDue reads the due date typed, in loc, at the time of day old has, or
// with old zero, the end of the day. Blank is none, the zero time.
func parseDue(typed string, old time.Time, loc *time.Location) (time.Time, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return time.Time{}, nil
	}
	day, err := recurring.ParseDate(typed)
	if err != nil {
		return time.Time{}, err
	}
	at := endOfDay
	if !old.IsZero() {
		old = old.In(loc)
		at = old.Hour()*60 + old.Minute()
	}
	return day.At(at, loc), nil
}

// dueField is due as the due date's field shows it, in loc; "" for none.
func dueField(due time.Time, loc *time.Location) string {
	if due.IsZero() {
		return ""
	}
	return due.In(loc).Format(time.DateOnly)
}

// dueAllDay reports whether due, where it is, has no time of its own.
func dueAllDay(due time.Time) bool { return due.Hour()*60+due.Minute() == endOfDay }

// taskDueText is when a task due at due is, or was, due, as seen at now:
// "due today", "due Tue", "due Jan 2", with the time if it has one of its
// own, and the year if it is not now's.
func taskDueText(due, now time.Time) string {
	due = due.In(now.Location())
	days := recurring.DateOf(due).DaysSince(recurring.DateOf(now))
	near := days > -7 && days < 7
	layout := "Jan 2"
	switch {
	case near:
		layout = "Mon"
	case due.Year() != now.Year():
		layout = "Jan 2 2006"
	}
	text := due.Format(layout)
	if days == 0 {
		text = "today"
	}
	if !dueAllDay(due) {
		text += due.Format(" 15:04")
	}
	return "due " + text
}

// overdue reports whether t has a due date gone by at now.
func overdue(t tasks.Task, now time.Time) bool { return !t.Due.IsZero() && now.After(t.Due) }

// withDueTags is ts, each with a due date given a tag saying when, as seen
// at now, as a recurring task has on the task screen. ts, and its tags,
// which sessions may share, are left alone.
func withDueTags(ts []tasks.Task, now time.Time) []tasks.Task {
	out := slices.Clone(ts)
	for i, t := range out {
		if !t.Due.IsZero() {
			out[i].Tags = append(slices.Clip(t.Tags), taskDueText(t.Due, now))
		}
	}
	return out
}

// dueTaskLine is t in the dashboard's task list: its tags, its title and,
// if it has a due date, when, in red with the title once it is overdue.
func dueTaskLine(t tasks.Task, now time.Time) line {
	l := taskLine(t)
	if t.Due.IsZero() {
		return l
	}
	when := go3270.Field{Content: "(" + taskDueText(t.Due, now) + ")", Color: go3270.Blue}
	if overdue(t, now) {
		when.Color, when.Intense = go3270.Red, true
		l[len(l)-1].Color = go3270.Red
	}
	return append(l, when)
}

// dueInput is the due date's row: its label, its field, called name, with
// content in it, and note after that, which ends the field.
func dueInput(row, cols int, name, content, note string) []go3270.Field {
	col := len(dueLabel) + 1
	out := []go3270.Field{
		{Row: row, Col: 0, Color: go3270.Turquoise, Content: dueLabel},
		{
			Row: row, Col: col, Write: true, Name: name, Content: cutRunes(content, dueWidth),
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
	}
	return append(out, placeLineAt(row, col+1+dueWidth, cols, line{{Content: note, Color: go3270.Blue, Autoskip: true}})...)
}

// logDue logs that the task titled title was given the due date due, as its
// field shows it, or had it taken off.
func logDue(logf func(string, ...any), title, due string) {
	if due == "" {
		logf("removed the due date of task %q", title)
		return
	}
	logf("set the due date of task %q to %s", title, due)
}
