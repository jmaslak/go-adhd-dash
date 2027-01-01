// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/agenda"
	"github.com/jmaslak/go-adhd-dash/internal/busy"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// Fixed rows at the top of the screen: the title, then the busy indicator's
// banner with its details on the row below. Everything from firstBodyRow
// down to the spacer above the bottom banner is shared between the agenda
// and the task list, but for the user's timer, when they have one, on
// firstBodyRow with a blank row below it, the agenda and tasks after.
const (
	titleRow     = 0
	busyRow      = 1
	firstBodyRow = 4
)

// dashboardTitle is the name at the left of the dashboard's title row.
const dashboardTitle = "EXEC/3270 DASHBOARD"

// soonThreshold is how close a meeting's start must be for it to be called
// out as coming up.
const soonThreshold = 15 * time.Minute

// line is one row's worth of fields, each placed after the previous one.
type line []go3270.Field

// buildDashboard renders the dashboard for a rows x cols screen. page selects
// which page of tasks is shown; it is clamped to the pages that exist, and
// the page actually shown is returned with the page count. checklistAt maps
// the rows of the checklists shown in the task list to their IDs.
func buildDashboard(rows, cols int, v view, page int, luName string) (screen go3270.Screen, shownPage, totalPages int, checklistAt map[int]int) {
	// The busy banner is repeated just above the help line, with the
	// command line above it.
	commandRow, bottomBannerRow, helpRow := dashboardCommandRow(rows), rows-2, rows-1

	// The timer, when there is one, takes the first rows, blank above it
	// (as the row above firstBodyRow always is) and below.
	timer := timerStatus(v, cols)
	bodyRow := firstBodyRow
	if timer != nil {
		bodyRow += 2
	}

	// Rows available between the fixed top and the command line: two
	// section headers and a blank spacer between the sections come out of
	// it; what remains is split between agenda and task lines. With no
	// calendar there is no agenda section, and the tasks have it all.
	body := commandRow - bodyRow
	content := body - 3

	// The first page shows the whole agenda, even if that leaves no room
	// for tasks; later pages show two fifths of it and more tasks.
	var firstAgenda, restAgenda []line
	if v.AgendaEnabled {
		firstAgenda = agendaContent(v, max(content*2/5, min(len(agendaEvents(v)), content)), cols)
		restAgenda = agendaContent(v, content*2/5, cols)
	} else {
		content = body - 1
	}
	firstRows := max(content-len(firstAgenda), 0)
	restRows := max(content-len(restAgenda), 1)

	entries, open := taskEntries(v)
	totalPages = 1
	if extra := len(entries) - firstRows; extra > 0 {
		totalPages += (extra + restRows - 1) / restRows
	}
	shownPage = min(max(page, 0), totalPages-1)
	agendaLines, start, taskRows := firstAgenda, 0, firstRows
	if shownPage > 0 {
		agendaLines, start, taskRows = restAgenda, firstRows+(shownPage-1)*restRows, restRows
	}
	end := min(start+taskRows, len(entries))
	pageEntries := entries[start:end]

	screen = titleFields(cols, dashboardTitle, v.Now)
	screen = append(screen, titleWeather(cols, len(dashboardTitle), v)...)
	badge, detail := busyState(v)
	if badge.Content != "" {
		screen = append(screen, banner(busyRow, cols, badge), banner(bottomBannerRow, cols, badge))
		screen = append(screen, placeLine(busyRow+1, cols, detail)...)
	} else {
		screen = append(screen, placeLine(busyRow, cols, detail)...)
	}
	if timer != nil {
		// A field of its own starts the blank row below, at its first
		// column, so that the timer's field, reversed when it flashes,
		// ends with its own row rather than running on through this one.
		screen = append(screen, placeLine(firstBodyRow, cols, timer)...)
		screen = append(screen, go3270.Field{Row: firstBodyRow + 1, Col: 0})
	}

	row := bodyRow
	if v.AgendaEnabled {
		screen = append(screen, placeLine(row, cols, agendaHeader(v))...)
		row++
		for _, l := range agendaLines {
			screen = append(screen, placeLine(row, cols, l)...)
			row++
		}
		row++ // spacer
	}

	screen = append(screen, placeLine(row, cols, taskHeader(v, open, shownPage, totalPages, len(pageEntries)))...)
	row++
	checklistAt = map[int]int{}
	for _, e := range pageEntries {
		if e.checklistID != 0 {
			checklistAt[row] = e.checklistID
		}
		screen = append(screen, placeLine(row, cols, e.line)...)
		row++
	}
	if v.TasksErr == nil && !v.TasksLoading && len(entries) == 0 {
		screen = append(screen, placeLine(row, cols, line{{Content: "All tasks completed!"}})...)
	}

	screen = append(screen, commandLine(commandRow, cols, v.Message)...)

	help := "PF3=Exit PF4=Calc PF7=Up PF8=Dn PF9=Cal PF10=Tasks"
	if v.BusyKeys {
		help = "PF1=Busy PF2=Off " + help
	}
	// PF11 and the LU name are left off, in that order of preference, when
	// they would not fit: chat is also on the help screen, and the LU name
	// is only for reference.
	for _, extra := range []string{" PF11=Chat", "   LU " + luName} {
		if extra != "   LU " && len(help)+len(extra) <= cols-1 {
			help += extra
		}
	}
	screen = append(screen,
		go3270.Field{Row: helpRow, Col: 0, Color: go3270.Blue, Content: truncate(help, cols-1)},
	)
	return screen, shownPage, totalPages, checklistAt
}

// timerStatus is the dashboard's line about the user's timer, cols wide
// at most: what it is for and how long it has left, counting down as the
// dashboard redraws, or that its time is up; nothing with no timer. It is
// stopped or dismissed on the timer screen. The note is cut to the room
// the rest of the line leaves, and left out with none, so that the rest is
// always whole. Once the time is up, the line is one field in red, the
// whole row in reverse video every other second, as the timer's DONE
// flashes; or, for a user who avoids flashing, steadily red.
func timerStatus(v view, cols int) line {
	label := go3270.Field{Content: "Timer:", Color: go3270.Turquoise}
	switch {
	case v.TimerErr != nil:
		return line{label, {Content: "could not be read: " + v.TimerErr.Error(), Color: go3270.Red}}
	case !v.HasTimer:
		return nil
	}
	t := v.Timer
	var rest line
	if !v.Now.Before(t.End) {
		rest = line{{Content: "time is up. Type TIMER to dismiss it.", Color: go3270.Red, Intense: true}}
	} else {
		left := timeLeft(t.End, v.Now)
		rest = line{
			{Content: clockText(left, t.Total) + " left,", Color: countdownColor(left), Intense: true},
			{Content: "ends " + endText(t.End, v.Now), Color: go3270.Blue},
		}
	}

	l := line{label}
	if t.Note != "" && t.Note != timerNoteless {
		// The note's field takes a column before it, and its comma one.
		room := cols - lineWidth(l) - lineWidth(rest) - 2
		if note := cutRunes(t.Note, room); note != "" {
			l = append(l, go3270.Field{Content: note + ",", Color: go3270.White, Intense: true})
		}
	}
	l = append(l, rest...)
	if v.Now.Before(t.End) {
		return l
	}

	// Done: the fields run together, each attribute's column a space, so
	// as wide as before.
	words := make([]string, len(l))
	for i, f := range l {
		words[i] = f.Content
	}
	done := go3270.Field{Content: strings.Join(words, " "), Color: go3270.Red, Intense: true}
	if timerFlashOn(v) {
		done.Highlighting = go3270.ReverseVideo
		done.Content += strings.Repeat(" ", max(cols-1-utf8.RuneCountInString(done.Content), 0))
	}
	return line{done}
}

// timerFlashOn reports whether the dashboard's line about a timer whose
// time is up is in reverse video at v.Now: every other second, as the
// timer's DONE flashes, but never for a user who avoids flashing.
func timerFlashOn(v view) bool {
	return v.Now.Unix()%2 == 0 && !v.NoFlash
}

// timerRedraw is when the dashboard, showing v, is next redrawn for the
// user's timer, sooner than its refresh may be: each second while its
// line flashes, and as it runs out, so that its time is up on time; zero
// for no need.
func timerRedraw(v view) time.Time {
	switch {
	case !v.HasTimer:
		return time.Time{}
	case v.Now.Before(v.Timer.End):
		return v.Timer.End.Add(5 * time.Millisecond)
	case v.NoFlash:
		return time.Time{}
	}
	return nextRedraw(v.Now, time.Second)
}

// lineWidth is how many columns l takes when placed: each field's
// content and the column before it, which holds its attribute. A line
// fits a screen cols wide if this is no more than cols.
func lineWidth(l line) int {
	w := 0
	for _, f := range l {
		w += 1 + utf8.RuneCountInString(f.Content)
	}
	return w
}

// titleFields is the title row: title on the left, the clock on the right.
func titleFields(cols int, title string, now time.Time) go3270.Screen {
	clock, clockCol := titleClock(cols, len(title), now)
	return go3270.Screen{
		{Row: titleRow, Col: 0, Intense: true, Color: go3270.White, Content: title},
		{Row: titleRow, Col: clockCol, Intense: true, Color: go3270.White, Content: clock},
	}
}

// titleClock is the clock in the title row at now, and the column of its
// attribute byte, after a title titleWidth long.
func titleClock(cols, titleWidth int, now time.Time) (clock string, col int) {
	clock = now.Format("Mon Jan 2 15:04:05")
	return clock, max(cols-len(clock)-2, titleWidth+2)
}

// tintTitle turns screen's title row, as made by titleFields, into one
// field in reverse video in color: black on color, the whole row. Its
// attribute byte goes in the last column of the last row, so that the color
// reaches column 0 too, and anything on the last row running into that
// column is cut short by one. A banner below the title row the same color
// (as the dashboard's busy banner is while it is tinted for the same state)
// is made part of the same field, so that nothing between them is left
// uncolored. The field runs to the next field placed on the screen, with
// one added at the start of the row after it to end it if there is none.
func tintTitle(screen go3270.Screen, rows, cols int, color go3270.Color) go3270.Screen {
	text := []rune(strings.Repeat(" ", cols))
	out := make(go3270.Screen, 0, len(screen)+2)
	end := rows * cols
	for _, f := range screen {
		n := utf8.RuneCountInString(f.Content)
		switch {
		case f.Row == titleRow && f.Col+1+n <= cols:
			copy(text[f.Col+1:], []rune(f.Content))
			continue
		case f.Row == titleRow && f.Col == cols-1 && !f.Write && f.Color == color && f.Highlighting == go3270.ReverseVideo:
			text = append(text, []rune(f.Content)...) // a banner on the row below
			continue
		case f.Row == rows-1 && f.Col+n >= cols-1:
			f.Content = truncate(f.Content, max(cols-2-f.Col, 0))
		}
		end = min(end, f.Row*cols+f.Col)
		out = append(out, f)
	}
	if end > len(text) {
		out, end = append(out, go3270.Field{Row: len(text) / cols, Col: len(text) % cols}), len(text)
	}
	return append(out, go3270.Field{
		Row: rows - 1, Col: cols - 1, Content: string(text[:end]),
		Color: color, Highlighting: go3270.ReverseVideo,
	})
}

// headerColor is the color the title row is tinted for the busy light: red
// while busy, green while available, and none (false) while off, or with no
// one controlling it.
func headerColor(src busy.Source) (go3270.Color, bool) {
	if src == nil {
		return 0, false
	}
	switch s := src.Status(); {
	case !s.Enabled:
	case s.Light == "red":
		return go3270.Red, true
	case s.Light == "green":
		return go3270.Green, true
	}
	return 0, false
}

// dashboardCommandRow is the row of the dashboard's command line.
func dashboardCommandRow(rows int) int { return rows - 3 }

// appendMessageRows adds the two rows at the bottom of most screens: the
// message row, saying what the last key did, red when isError and green
// when not, or with no message, the screen's prompt in blue; then the help
// row, the screen's keys, cut to fit.
func appendMessageRows(screen go3270.Screen, rows, cols int, message string, isError bool, prompt, help string) go3270.Screen {
	color := go3270.Red
	if !isError {
		color = go3270.Green
		if message == "" {
			message, color = prompt, go3270.Blue
		}
	}
	screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: color, Intense: isError}})...)
	return append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate(help, cols-1)})
}

// placeLine positions a line's fields on row, one after the other. Each
// field's attribute byte takes a column of its own before its content, and
// content that would run past the right edge is cut off.
func placeLine(row, cols int, l line) []go3270.Field {
	return placeLineAt(row, 0, cols, l)
}

// placeLineAt is placeLine starting at col rather than the left edge.
func placeLineAt(row, col, cols int, l line) []go3270.Field {
	var out []go3270.Field
	for _, f := range l {
		room := cols - col - 1
		if room <= 0 {
			break
		}
		f.Row, f.Col = row, col
		f.Content = truncate(f.Content, room)
		out = append(out, f)
		col += 1 + utf8.RuneCountInString(f.Content)
	}
	return out
}

// busyState is the busy light's state, a badge naming it, shown as a
// banner, and a detail line to go under it: the user's next meeting, from
// their calendar, and for a user who controls the light, anything wrong
// with the flag. The badge is empty when no one controls the light.
func busyState(v view) (badge go3270.Field, detail line) {
	detail = nextMeeting(v)
	if !v.BusyEnabled {
		return go3270.Field{}, detail
	}
	s := v.Busy
	if v.BusyKeys && s.Problem != "" {
		detail = append(detail, go3270.Field{Content: "(busy light: " + s.Problem + ")", Color: go3270.Yellow})
	}
	switch s.Light {
	case "red":
		badge = go3270.Field{Content: "** IN MEETING **", Color: go3270.Red, Highlighting: go3270.ReverseVideo}
	case "green":
		badge = go3270.Field{Content: "** AVAILABLE **", Color: go3270.Green, Highlighting: go3270.ReverseVideo}
	default:
		badge = go3270.Field{Content: "** NOT IN MEETING **", Color: go3270.Green}
	}
	return badge, detail
}

// banner fills all of row with f's content centered. Its attribute byte goes
// in the last column of the row above, so that reverse video reaches column 0
// too; the field placed at the start of the row below ends it, so that row
// must have one.
func banner(row, cols int, f go3270.Field) go3270.Field {
	text := truncate(f.Content, cols)
	pad := cols - utf8.RuneCountInString(text)
	f.Row, f.Col = row-1, cols-1
	f.Content = strings.Repeat(" ", pad/2) + text + strings.Repeat(" ", pad-pad/2)
	return f
}

// nextMeeting describes the user's meetings under way or the next one,
// from their calendar, by the same rules as the agenda and within the same
// agendaWindow, so that the two agree. It is empty for a user with no
// calendar, and until theirs has been read: the busy indicator's feed
// counts to its own owner's next calendar entry of any kind, all-day ones
// included, which is no one else's to show.
func nextMeeting(v view) line {
	if !v.AgendaEnabled || v.Agenda.Fetched.IsZero() {
		return line{{}}
	}
	if now := meetingsNow(v); len(now) > 0 {
		l := line{{Content: "Meeting now:"}}
		for i, e := range now {
			title := meetingTitle(e, 0, false)
			if i < len(now)-1 {
				title[len(title)-1].Content += ","
			}
			l = append(l, title...)
		}
		return l
	}
	for _, e := range v.Agenda.Upcoming(v.Now) {
		if isMeeting(e) && e.Start.After(v.Now) && e.Start.Before(v.Now.Add(agendaWindow)) {
			return append(line{{Content: "Next meeting in " + duration(e.Start.Sub(v.Now)) + ":"}}, meetingTitle(e, 0, false)...)
		}
	}
	return line{{Content: "No meetings in next 24 hours"}}
}

// meetingsNow are the calendar's timed meetings under way.
func meetingsNow(v view) []agenda.Event {
	if !v.AgendaEnabled {
		return nil
	}
	var out []agenda.Event
	for _, e := range v.Agenda.Upcoming(v.Now) {
		if isMeeting(e) && !e.Start.After(v.Now) {
			out = append(out, e)
		}
	}
	return out
}

// outOfOfficeTitle matches the titles of out-of-office events. The calendar
// client does not pass on Google's event type, so the title is all there is
// to go on.
var outOfOfficeTitle = regexp.MustCompile(`(?i)out of (the )?office|\booo\b`)

// isMeeting reports whether e belongs on the dashboard: all-day and
// out-of-office events are not meetings.
func isMeeting(e agenda.Event) bool {
	return !e.AllDay && !outOfOfficeTitle.MatchString(e.Summary)
}

// meetingName is e's title, or a stand-in when it has none, after its
// calendar alias in brackets when it has one.
func meetingName(e agenda.Event) string {
	if e.Calendar != "" {
		return calendarTag(e) + " " + meetingTitleText(e)
	}
	return meetingTitleText(e)
}

// meetingTitleText is e's title, or a stand-in when it has none.
func meetingTitleText(e agenda.Event) string {
	if e.Summary == "" {
		return "(No title)"
	}
	return e.Summary
}

// calendarTag is e's calendar alias in brackets.
func calendarTag(e agenda.Event) string {
	return "[" + e.Calendar + "]"
}

// declinedMark goes before the title of a meeting every other person
// invited to declined.
var declinedMark = go3270.Field{Content: "X", Color: go3270.Red, Intense: true}

// meetingTitle is e's name (see meetingName) in color, with declinedMark
// between its calendar alias and its title when every other person invited
// declined.
func meetingTitle(e agenda.Event, color go3270.Color, intense bool) line {
	if !e.OthersDeclined {
		return line{{Content: meetingName(e), Color: color, Intense: intense}}
	}
	var l line
	if e.Calendar != "" {
		l = append(l, go3270.Field{Content: calendarTag(e), Color: color, Intense: intense})
	}
	return append(l, declinedMark, go3270.Field{Content: meetingTitleText(e), Color: color, Intense: intense})
}

// agendaHeader titles the agenda, noting a calendar that cannot be read.
func agendaHeader(v view) line {
	l := line{{Content: "AGENDA (next 24 hours)", Color: go3270.Turquoise, Intense: true}}
	switch {
	case v.Agenda.Err != nil && v.Agenda.Fetched.IsZero():
		l = append(l, go3270.Field{Content: "calendar unavailable: " + agendaErrorText(v.Agenda.Err), Color: go3270.Red})
	case v.Agenda.Err != nil:
		l = append(l, go3270.Field{
			Content: fmt.Sprintf("stale, from %s: %s", v.Agenda.Fetched.Format("15:04"), agendaErrorText(v.Agenda.Err)),
			Color:   go3270.Yellow,
		})
	}
	return l
}

// agendaWindow is how far ahead the agenda looks.
const agendaWindow = 24 * time.Hour

// agendaEvents are the meetings under way or starting within agendaWindow.
func agendaEvents(v view) []agenda.Event {
	var out []agenda.Event
	for _, e := range v.Agenda.Upcoming(v.Now) {
		if isMeeting(e) && e.Start.Before(v.Now.Add(agendaWindow)) {
			out = append(out, e)
		}
	}
	return out
}

// agendaContent is the agenda's lines, at most limit of them (but always at
// least one): the agendaEvents, the last line summarizing any that did not
// fit.
func agendaContent(v view, limit, cols int) []line {
	limit = max(limit, 1)
	upcoming := agendaEvents(v)
	if len(upcoming) == 0 {
		if v.Agenda.Fetched.IsZero() {
			return []line{{{Content: "Waiting for calendar", Color: go3270.Blue}}}
		}
		return []line{{{Content: "Nothing on the calendar in the next 24 hours"}}}
	}

	shown := upcoming
	if len(shown) > limit {
		shown = shown[:limit-1]
	}

	var out []line
	today := dayOf(v.Now)
	lastDay := time.Time{}
	nextMarked := false
	for _, e := range shown {
		day := dayOf(e.Start)
		if day.Before(today) {
			day = today // began before today; still running
		}
		dayLabel := ""
		if !day.Equal(lastDay) {
			dayLabel = dayName(day, today)
			lastDay = day
		}

		when := e.Start.Format("15:04") + "-" + e.End.Format("15:04")

		var countdown string
		color, intense := go3270.Green, false
		switch {
		case !e.Start.After(v.Now):
			countdown, color, intense = "NOW", go3270.Yellow, true
		case !nextMarked:
			nextMarked = true
			countdown = "in " + duration(e.Start.Sub(v.Now))
			if e.Start.Sub(v.Now) <= soonThreshold {
				color, intense = go3270.Yellow, true
			} else {
				color = go3270.White
			}
		}
		if !day.Equal(today) {
			color, intense = go3270.Blue, false
		}

		text := fmt.Sprintf("%-5s %-11s %-8s", dayLabel, when, countdown)
		out = append(out, append(line{{Content: text, Color: color, Intense: intense}}, meetingTitle(e, color, intense)...))
	}
	if len(shown) < len(upcoming) {
		out = append(out, line{{Content: fmt.Sprintf("      ... and %d more", len(upcoming)-len(shown)), Color: go3270.Blue}})
	}
	return out
}

// taskHeader titles the task list with its count of open tasks and page,
// pointing to the next page when the agenda has left this one no room for
// tasks, and noting tasks not yet or no longer fetched.
func taskHeader(v view, open, page, totalPages, onPage int) line {
	l := line{{Content: "TASKS", Color: go3270.Turquoise, Intense: true}}
	status, ok := tasksStatus(v.TasksErr, v.TasksFetched, v.TasksLoading)
	if !ok {
		return append(l, status)
	}
	info := fmt.Sprintf("%d open", open)
	if totalPages > 1 {
		info += fmt.Sprintf(", page %d/%d", page+1, totalPages)
	}
	if onPage == 0 && open > 0 {
		info += ", PF8 to see them"
	}
	l = append(l, go3270.Field{Content: info, Color: go3270.Blue})
	if status.Content != "" {
		l = append(l, status)
	}
	return l
}

// tasksStatus notes, for a task list's heading, that the tasks are still
// being fetched from Trello for the first time, could not be fetched, or
// are left from a fetch before one that failed; it is empty when they are
// as fetched. ok is false when there are no tasks to list.
func tasksStatus(err error, fetched time.Time, loading bool) (note go3270.Field, ok bool) {
	switch {
	case loading:
		return go3270.Field{Content: "fetching from Trello", Color: go3270.Blue}, false
	case err != nil && fetched.IsZero():
		return go3270.Field{Content: err.Error(), Color: go3270.Red}, false
	case err != nil:
		return go3270.Field{Content: fmt.Sprintf("stale, from %s: %s", fetched.Format("15:04"), err), Color: go3270.Yellow}, true
	}
	return go3270.Field{}, true
}

// taskEntry is one line of the dashboard's task list, with the ID of the
// checklist it shows, zero for a task.
type taskEntry struct {
	line        line
	checklistID int
}

// taskEntries is the dashboard's task list, and how many of its lines are
// open tasks: the tasks, then the recurring tasks due, due soon or due
// later today, each tagged [recurring] (those due later than soon, in
// blue, not counted as open; those hidden until due, only once due), then the starred checklists, each as a task
// tagged [checklist], or the reason any of them could not be read. The task
// screen lists the tasks and every recurring task, but no checklists.
func taskEntries(v view) (entries []taskEntry, open int) {
	for _, t := range v.Tasks {
		entries = append(entries, taskEntry{line: dueTaskLine(t, v.Now)})
	}
	if v.TasklistsErr != nil {
		entries = append(entries, taskEntry{line: line{
			{Content: tasklistDashTag, Color: go3270.Turquoise},
			{Content: v.TasklistsErr.Error(), Color: go3270.Red},
		}})
	}
	if v.RecurringErr != nil {
		entries = append(entries, taskEntry{line: line{
			{Content: recurringDashTag, Color: go3270.Turquoise},
			{Content: v.RecurringErr.Error(), Color: go3270.Red},
		}})
	}
	for _, r := range v.Recurring {
		if r.HideUntilDue && !r.IsDue(v.Now) {
			continue
		}
		// Those in red or green, due or due soon, are open; those in
		// blue, due later today, are not.
		switch {
		case r.IsDue(v.Now) || dueSoon(r, v.Now):
			entries = append(entries, taskEntry{line: recurringTaskLine(r, v.Now)})
			open++
		case laterToday(r, v.Now):
			entries = append(entries, taskEntry{line: recurringTaskLine(r, v.Now)})
		}
	}
	if v.ChecklistsErr != nil {
		entries = append(entries, taskEntry{line: line{
			{Content: checklistTag, Color: go3270.Turquoise},
			{Content: v.ChecklistsErr.Error(), Color: go3270.Red},
		}})
	}
	for _, l := range v.Checklists {
		if l.Active {
			entries = append(entries, taskEntry{line: checklistTaskLine(l), checklistID: l.ID})
			open++
		}
	}
	return entries, open + len(v.Tasks)
}

// checklistTag is where a task's tags go for a checklist in the task
// list.
const checklistTag = "[checklist]"

// checklistTaskLine is checklist l in the task list, colored as a task is:
// its tag, then its name and how many of its items are done.
func checklistTaskLine(l checklist.Checklist) line {
	done := 0
	for _, it := range l.Items {
		if it.Done {
			done++
		}
	}
	return line{
		{Content: checklistTag, Color: go3270.Turquoise},
		{Content: fmt.Sprintf("%s (%d/%d)", l.Name, done, len(l.Items)), Color: go3270.Green, Intense: true},
	}
}

// taskLine is one task: its tags, if any, then its title.
func taskLine(t tasks.Task) line {
	var l line
	if prefix := taskPrefix(t); prefix != "" {
		l = append(l, go3270.Field{Content: prefix, Color: go3270.Turquoise})
	}
	return append(l, go3270.Field{Content: t.Title, Color: go3270.Green, Intense: true})
}

// dayOf is midnight at the start of t's day.
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// dayName labels day relative to today.
func dayName(day, today time.Time) string {
	switch {
	case day.Equal(today):
		return "Today"
	case day.Equal(today.AddDate(0, 0, 1)):
		return "Tmrw"
	default:
		return day.Format("Mon")
	}
}

// duration renders d in whole minutes as "45m" or "2h05".
func duration(d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh%02d", minutes/60, minutes%60)
}

// truncate shortens s to at most width runes, marking a cut with a trailing
// ">". A plain ASCII marker is used because an ellipsis has no EBCDIC
// mapping and some clients draw the substitute as a box.
func truncate(s string, width int) string {
	if utf8.RuneCountInString(s) <= width {
		return s
	}
	if width <= 0 {
		return ""
	}
	r := []rune(s)
	return string(r[:width-1]) + ">"
}

// dashboardState is what one session keeps of its dashboard.
type dashboardState struct {
	page        int         // the page of tasks shown
	checklistAt map[int]int // the checklists, as last shown, by row

	lights  lightWatch  // the busy state shown, to redraw when it changes
	busy    busy.Status // that state, as last drawn
	timerAt time.Time   // when to redraw for the timer; zero for no need
}

// drawDashboard draws the dashboard.
func (s *session) drawDashboard(now time.Time) frame {
	light, keys := s.cfg.lightFor(s.user)
	v := gather(s.cfg, now, s.cfg.agendaFor(s.user), s.cfg.tasksFor(s.user), ownerOf(s.user), light)
	v.BusyKeys, v.Message = keys != nil, s.message
	if v.HasTimer {
		v.NoFlash = prefsOf(s.cfg.Users, ownerOf(s.user)).NoFlash
	}
	s.dash.timerAt = timerRedraw(v)
	s.dash.busy = v.Busy
	f := frame{row: dashboardCommandRow(s.rows), col: commandInputCol + 1}
	f.screen, s.dash.page, s.totalPages, s.dash.checklistAt = buildDashboard(s.rows, s.cols, v, s.dash.page, s.lu)
	return f
}

// keyDashboard acts on a key on the dashboard.
func (s *session) keyDashboard(resp go3270.Response) {
	// Each PF key does what its command does; Enter runs the command typed,
	// and with none typed opens the checklist the cursor is on, or like
	// Clear and anything else, just redraws.
	typed := resp.Values[commandField]
	if resp.AID == go3270.AIDEnter && typed == "" {
		if id, ok := s.dash.checklistAt[resp.Row]; ok {
			s.mode, s.checklist = modeChecklist, checklistState{owner: s.user.ID, open: id}
		}
		return
	}
	if resp.AID != go3270.AIDEnter {
		_, keys := s.cfg.lightFor(s.user)
		typed = pfCommand(resp.AID, keys != nil)
	}
	if typed != "" {
		s.runCommand(typed)
	}
}
