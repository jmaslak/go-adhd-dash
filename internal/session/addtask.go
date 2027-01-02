// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// TaskAdder adds tasks for the add-task screen.
type TaskAdder interface {
	// Destinations are the tasklists a task can be added to.
	Destinations() ([]tasks.Destination, error)

	// Add adds a task to d, due at due (zero for no due date).
	Add(title string, due time.Time, d tasks.Destination) error
}

// Add-task screen layout: the title field, the due date's, the field for the
// tasklist's number below it, then the numbered tasklists to pick from, down
// to the message and help rows.
const (
	atTitleRow     = 3
	atTitleLabel   = "Title ===>"
	atDueRow       = 4
	atListRow      = 5
	atListsRow     = 7 // the tasklists' heading
	atListLabel    = "List  ===>"
	atListWidth    = 3
	atListNumWidth = 4 // a tasklist's number, with its attribute byte

	atTitleField = "title"
	atDueField   = "due"
	atListField  = "list"

	atPrompt = "Type the title and the list's number, then press Enter."
)

// addTaskState is one session's add-task screen.
type addTaskState struct {
	// dests are the tasklists as last shown, by number less one.
	dests []tasks.Destination

	// title, due and list are what was typed, drawn again when it could
	// not be added.
	title, due, list string

	message string
	isError bool

	// cursorOnList puts the cursor on the tasklist's field, which is what
	// the message is about.
	cursorOnList bool

	// cursorOnDue puts it on the due date's.
	cursorOnDue bool
}

// buildAddTask renders the add-task screen, and where the cursor goes: the
// title, unless the due date or tasklist is what needs fixing.
func buildAddTask(rows, cols int, now time.Time, adder TaskAdder, a *addTaskState) (screen go3270.Screen, cursorRow, cursorCol int) {
	screen = titleFields(cols, "ADD TASK", now)
	screen = append(screen, placeLine(1, cols, line{{Content: "Added at the bottom of the selected list.", Color: go3270.Blue}})...)

	titleCol := len(atTitleLabel) + 1
	screen = append(screen,
		go3270.Field{Row: atTitleRow, Col: 0, Color: go3270.Turquoise, Content: atTitleLabel},
		go3270.Field{
			Row: atTitleRow, Col: titleCol, Write: true, Name: atTitleField, Content: cutRunes(a.title, cols-titleCol-2),
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the title field at the edge of the screen.
		go3270.Field{Row: atTitleRow, Col: cols - 1},
	)

	screen = append(screen, dueInput(atDueRow, cols, atDueField, a.due, dueHint)...)

	a.dests = nil
	var loadErr error
	if adder == nil {
		loadErr = errors.New("adding tasks is not available")
	} else {
		a.dests, loadErr = adder.Destinations()
	}
	listRow, listCol := atListRow, len(atListLabel)+1
	switch {
	case loadErr != nil:
		screen = append(screen, placeLine(atListsRow, cols, line{{Content: loadErr.Error(), Color: go3270.Red, Intense: true}})...)
	case len(a.dests) == 0:
		screen = append(screen, placeLine(atListsRow, cols, line{{
			Content: "No lists are shown on MY TASKS; choose some in SETTINGS.", Color: go3270.Red, Intense: true,
		}})...)
	default:
		heading := fmt.Sprintf("%*s  %s", atListNumWidth-1, "No.", "Tasklist [tag]")
		screen = append(screen, go3270.Field{
			Row: atListsRow, Col: 0, Color: go3270.Turquoise, Highlighting: go3270.Underscore,
			Content: heading + strings.Repeat(" ", max(cols-1-len(heading), 0)),
		})
		// The tasklists run from below their heading to above the message
		// row, less a blank row.
		limit := max(rows-3-(atListsRow+1), 1)
		shown := a.dests
		if len(shown) > limit {
			shown = shown[:limit-1]
		}
		for i, d := range shown {
			l := line{
				{Content: fmt.Sprintf("%*d", atListNumWidth-1, i+1), Color: go3270.White, Intense: true},
				{Content: d.List, Color: go3270.Green},
			}
			if d.Tag != "" {
				l = append(l, go3270.Field{Content: "[" + d.Tag + "]", Color: go3270.Turquoise})
			}
			screen = append(screen, placeLine(atListsRow+1+i, cols, l)...)
		}
		if len(shown) < len(a.dests) {
			screen = append(screen, placeLine(atListsRow+1+len(shown), cols, line{{
				Content: fmt.Sprintf("     ... and %d more, %d to %d", len(a.dests)-len(shown), len(shown)+1, len(a.dests)), Color: go3270.Blue,
			}})...)
		}
	}

	list := a.list
	if list == "" && len(a.dests) == 1 {
		list = "1"
	}
	screen = append(screen,
		go3270.Field{Row: listRow, Col: 0, Color: go3270.Turquoise, Content: atListLabel},
		go3270.Field{
			Row: listRow, Col: listCol, Write: true, Name: atListField, Content: list,
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the tasklist's field.
		go3270.Field{Row: listRow, Col: listCol + 1 + atListWidth},
	)

	message, color := a.message, go3270.Red
	if message == "" {
		message, color = atPrompt, go3270.Blue
	}
	screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: color, Intense: a.isError}})...)
	screen = append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Cancel Enter=Add", cols-1)})

	if a.cursorOnList {
		return screen, listRow, listCol + 1
	}
	if a.cursorOnDue {
		return screen, atDueRow, len(dueLabel) + 2
	}
	return screen, atTitleRow, titleCol + 1
}

// handle acts on a key pressed on the add-task screen, reporting whether to
// go back to the task screen, and if a task was added, what to say there. PF3
// leaves; Enter adds the task typed to the tasklist picked, staying with what
// was typed, and why, when it cannot be added. The due date is in loc.
func (a *addTaskState) handle(resp go3270.Response, adder TaskAdder, loc *time.Location) (leave bool, added string) {
	a.message, a.isError, a.cursorOnList, a.cursorOnDue = "", false, false, false
	if resp.AID == go3270.AIDPF3 {
		return true, ""
	}
	if resp.AID != go3270.AIDEnter {
		return false, ""
	}
	a.title, a.due, a.list = resp.Values[atTitleField], resp.Values[atDueField], resp.Values[atListField]
	title := strings.TrimSpace(a.title)
	due, dueErr := parseDue(a.due, loc)
	n, err := strconv.Atoi(strings.TrimSpace(a.list))
	switch {
	case adder == nil || len(a.dests) == 0:
		a.message, a.isError = "There is no list to add a task to.", true
		return false, ""
	case title == "":
		a.message, a.isError = "Type the task's title.", true
		return false, ""
	case dueErr != nil:
		a.message, a.isError, a.cursorOnDue = upperFirst(dueErr.Error())+".", true, true
		return false, ""
	case err != nil || n < 1 || n > len(a.dests):
		a.message, a.isError, a.cursorOnList = fmt.Sprintf("Type a list's number, 1 to %d.", len(a.dests)), true, true
		return false, ""
	}

	d := a.dests[n-1]
	if err := adder.Add(title, due, d); err != nil {
		a.message, a.isError = "Could not add: "+err.Error(), true
		return false, ""
	}
	return true, fmt.Sprintf("Added %s to %s.", taskName(tasks.Task{Title: title}), d.List)
}

// taskAdder adds tasks for the session's add-task screen; nil for none.
func (s *session) taskAdder() TaskAdder {
	if s.cfg.Tasklists == nil {
		return nil
	}
	return s.tasks.adder(s.cfg.ownTasks(s.user))
}

// drawAddTask draws the add-task screen.
func (s *session) drawAddTask(now time.Time) frame {
	return newFrame(buildAddTask(s.rows, s.cols, now, s.taskAdder(), &s.addTask))
}

// keyAddTask acts on a key on the add-task screen.
func (s *session) keyAddTask(resp go3270.Response) {
	if leave, added := s.addTask.handle(resp, s.taskAdder(), s.now().Location()); leave {
		s.mode = modeTasks
		if added != "" {
			s.tasks.message, s.tasks.isError = added, false
			s.logf("%s", added)
		}
	}
}
