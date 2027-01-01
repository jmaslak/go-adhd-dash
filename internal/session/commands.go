// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/racingmars/go3270"
)

// command is one command that can be typed on the dashboard or the command
// list.
type command struct {
	name    string
	aliases []string
	key     string // the PF key that does the same, if any
	what    string

	// hidden leaves the command off the command list; it still works.
	hidden bool

	// run does what the command asks, with the dashboard to come back to
	// already set as the screen.
	run func(s *session)
}

// commands are the commands, in the order the command list shows them.
var commands = []command{
	{name: "tasks", aliases: []string{"task"}, key: "PF10", what: "Every task, recurring too, to complete or edit", run: (*session).openTasks},
	{name: "cal", aliases: []string{"calendar"}, key: "PF9", what: "Show the calendar", run: (*session).openCalendar},
	{name: "calc", key: "PF4", what: "RPN calculator", run: func(s *session) { s.openCalc(false) }},
	{name: "dbm", what: "RPN calculator, in dBm mode", run: func(s *session) { s.openCalc(true) }},
	{name: "checklist", aliases: []string{"cl"}, what: "Checklists", run: (*session).openChecklists},
	{name: "timer", what: "Count down a time, then flash DONE", run: (*session).openTimer},
	{name: "weather", aliases: []string{"wx"}, what: "The next 24 hours' weather, by the hour", run: (*session).openWeather},
	{name: "busy", aliases: []string{"red"}, key: "PF1", what: "Mark yourself busy (red)", run: func(s *session) { s.setBusy('b') }},
	{name: "green", what: "Mark yourself available (green)", run: func(s *session) { s.setBusy('g') }},
	{name: "off", key: "PF2", what: "Not busy until the meetings under way end", run: func(s *session) { s.setBusy('o') }},
	{name: "up", aliases: []string{"prev"}, key: "PF7", what: "Previous page of tasks", run: func(s *session) { s.dash.page = max(s.dash.page-1, 0) }},
	{name: "down", aliases: []string{"next"}, key: "PF8", what: "Next page of tasks", run: func(s *session) { s.dash.page++ }}, // the dashboard keeps it to the pages there are
	{name: "refresh", key: "Enter", what: "Redraw the dashboard now", run: func(*session) {}},
	{name: "chat", key: "PF11", what: "Chat with the other sessions", run: func(s *session) { s.mode, s.chat = modeChat, chatState{} }},
	{name: "settings", what: "Your settings: Google calendar, Trello, password", run: (*session).openSettings},
	// On the settings screen, and still typed directly.
	{name: "google", aliases: []string{"gcal"}, what: "Connect your Google calendar; choose calendars", hidden: true, run: func(s *session) { s.openSetting("google", modeDashboard) }},
	{name: "trello", what: "Link Trello; choose the lists of your tasks", hidden: true, run: func(s *session) { s.openSetting("trello", modeDashboard) }},
	{name: "password", aliases: []string{"passwd"}, what: "Change your password", hidden: true, run: func(s *session) { s.openSetting("password", modeDashboard) }},
	{name: "admin", what: "Admin menu: shut down the server", run: (*session).openAdmin},
	{name: "help", aliases: []string{"?"}, what: "This list of commands", run: func(s *session) { s.mode = modeHelp }},
	{name: "exit", aliases: []string{"quit", "logoff"}, key: "PF3", what: "Disconnect", run: (*session).exit},
}

// lookupCommand finds the command typed, by name or alias, ignoring case.
func lookupCommand(typed string) (command, bool) {
	typed = strings.ToLower(strings.TrimSpace(typed))
	for _, c := range commands {
		if c.name == typed || slices.Contains(c.aliases, typed) {
			return c, true
		}
	}
	return command{}, false
}

// The command line: a label, the input field, then the last message.
const (
	commandField    = "command"
	commandLabel    = "Command ===>"
	commandInputCol = len(commandLabel) + 1 // the input field's attribute byte
	commandWidth    = 20
	commandMsgCol   = commandInputCol + 1 + commandWidth
)

// commandLine is the command line on row, with message after the input
// field. The message stops a column short of the edge, which may hold the
// attribute byte of a field on the row below.
func commandLine(row, cols int, message string) []go3270.Field {
	fields := []go3270.Field{
		{Row: row, Col: 0, Color: go3270.Turquoise, Content: commandLabel},
		{
			Row: row, Col: commandInputCol, Write: true, Name: commandField,
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the input field, and holds the message if there is one.
		{
			Row: row, Col: commandMsgCol, Color: go3270.Red, Intense: true,
			Content: truncate(message, max(cols-1-commandMsgCol-1, 0)),
		},
	}
	return fields
}

// buildHelp renders the list of commands, with a command line to run one,
// and where the cursor goes: the command field.
func buildHelp(rows, cols int, now time.Time, message string) (screen go3270.Screen, cursorRow, cursorCol int) {
	screen = titleFields(cols, "COMMANDS", now)

	format := func(name, key, what string) string {
		return truncate(name+strings.Repeat(" ", max(22-utf8.RuneCountInString(name), 1))+key+strings.Repeat(" ", max(7-len(key), 1))+what, cols-1)
	}
	heading := format("Command", "Key", "What it does")
	screen = append(screen, go3270.Field{
		Row: 2, Col: 0, Color: go3270.Turquoise, Highlighting: go3270.Underscore,
		Content: heading + strings.Repeat(" ", max(cols-1-len(heading), 0)),
	})

	row := 3
	for _, c := range commands {
		if c.hidden {
			continue
		}
		if row > rows-4 { // up to the command line
			break
		}
		name := c.name
		if len(c.aliases) > 0 {
			names := append([]string(nil), c.aliases...)
			sort.Strings(names)
			name += " (" + strings.Join(names, ", ") + ")"
		}
		screen = append(screen, go3270.Field{Row: row, Col: 0, Color: go3270.Green, Content: format(name, c.key, c.what)})
		row++
	}

	screen = append(screen, commandLine(rows-3, cols, message)...)
	screen = append(screen, go3270.Field{
		Row: rows - 1, Col: 0, Color: go3270.Blue,
		Content: truncate("PF3=Back Enter=Run the command typed", cols-1),
	})
	return screen, rows - 3, commandInputCol + 1
}

// fillScreen pads every protected field with spaces to the next attribute
// byte, so that the screen written without first being erased replaces
// everything shown before. Input fields are left as they are: written with
// their content dropped, whatever has been typed in them stays. The screen
// must have a field at the top left corner.
func fillScreen(screen go3270.Screen, rows, cols int) go3270.Screen {
	out := slices.Clone(screen)
	addr := func(f go3270.Field) int { return f.Row*cols + f.Col }
	sort.SliceStable(out, func(i, j int) bool { return addr(out[i]) < addr(out[j]) })
	for i := range out {
		if out[i].Write {
			out[i].Content = ""
			continue
		}
		next := rows * cols
		if i+1 < len(out) {
			next = addr(out[i+1])
		}
		if pad := next - addr(out[i]) - 1 - utf8.RuneCountInString(out[i].Content); pad > 0 {
			out[i].Content += strings.Repeat(" ", pad)
		}
	}
	return out
}

// pfCommand is the command a PF key on the dashboard runs, or "" for none.
// The busy indicator's keys do nothing without its control port, where they
// are not offered.
func pfCommand(aid go3270.AID, busyControl bool) string {
	for _, c := range commands {
		if c.key != "" && c.key != "Enter" && pfKeys[c.key] == aid {
			if (c.name == "busy" || c.name == "off") && !busyControl {
				return ""
			}
			return c.name
		}
	}
	return ""
}

// pfKeys are the PF keys commands are given, by name.
var pfKeys = map[string]go3270.AID{
	"PF1": go3270.AIDPF1, "PF2": go3270.AIDPF2, "PF3": go3270.AIDPF3, "PF4": go3270.AIDPF4,
	"PF5": go3270.AIDPF5, "PF7": go3270.AIDPF7, "PF8": go3270.AIDPF8, "PF9": go3270.AIDPF9,
	"PF10": go3270.AIDPF10, "PF11": go3270.AIDPF11,
}

// runCommand does what a command typed on the dashboard or the command list
// asks, or what the PF key doing the same asks. Unless the command goes to
// another screen, it comes back to the dashboard.
func (s *session) runCommand(typed string) {
	c, ok := lookupCommand(typed)
	if !ok {
		s.message = fmt.Sprintf("Unknown command %q; type help.", strings.TrimSpace(typed))
		return
	}
	s.mode = modeDashboard
	c.run(s)
}

// setBusy sets the user's busy state by hand, as the busy light's key does.
func (s *session) setBusy(key rune) {
	if _, keys := s.cfg.lightFor(s.user); keys == nil {
		s.message = "There is no busy light."
	} else if err := keys.Key(key); err != nil {
		s.message = "Could not set the busy light: " + err.Error()
	}
}

// openTasks opens the task screen.
func (s *session) openTasks() {
	if s.cfg.ownTasks(s.user) == nil {
		s.message = "No Trello lists are linked; link them in SETTINGS."
		return
	}
	s.mode, s.tasks = modeTasks, taskPageState{}
}

// openCalendar opens the calendar, at today.
func (s *session) openCalendar() {
	s.mode = modeCalendar
	s.calendar.goTo(s.now())
}

// openCalc opens the calculator, in dBm mode or not.
func (s *session) openCalc(dbm bool) {
	s.mode, s.calc.dbm = modeCalc, dbm
}

// openChecklists opens the list of checklists.
func (s *session) openChecklists() {
	if s.user == nil {
		s.message = "Checklists are for a logged-in user."
		return
	}
	s.mode, s.checklist = modeChecklist, checklistState{owner: s.user.ID}
}

// openTimer opens the timer.
func (s *session) openTimer() {
	if s.user == nil {
		s.message = "The timer is for a logged-in user."
		return
	}
	s.mode, s.timer = modeTimer, timerState{}
}

// openWeather opens the weather.
func (s *session) openWeather() {
	if s.cfg.Weather == nil {
		s.message = "The weather is not available."
		return
	}
	s.mode = modeWeather
}

// openSettings opens the settings screen.
func (s *session) openSettings() {
	if s.user == nil || s.cfg.Users == nil {
		s.message = "There is no user database to keep your settings in."
		return
	}
	s.mode = modeSettings
}

// openAdmin opens the admin menu, for an admin.
func (s *session) openAdmin() {
	if s.user != nil && !s.user.Admin {
		s.message = "The admin menu is for admins."
		return
	}
	s.mode = modeAdmin
}

// exit ends the session at once, with no farewell.
func (s *session) exit() {
	s.loggedOut, s.quit = true, true
}

// drawHelp draws the command list.
func (s *session) drawHelp(now time.Time) frame {
	return newFrame(buildHelp(s.rows, s.cols, now, s.message))
}

// keyHelp acts on a key on the command list.
func (s *session) keyHelp(resp go3270.Response) {
	switch typed := resp.Values[commandField]; {
	case resp.AID == go3270.AIDPF3:
		s.mode = modeDashboard
	case resp.AID == go3270.AIDEnter && typed != "":
		s.runCommand(typed)
	}
}
