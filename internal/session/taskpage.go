// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasks"
)

// TaskSource is what the task screen shows and changes: the user's tasks,
// or those on one tasklist, a *listView.
type TaskSource interface {
	// Snapshot is the tasks to show.
	Snapshot() tasks.Snapshot

	// Archive completes one task.
	Archive(t tasks.Task) error

	TaskMover

	// SetNotes changes one task's notes, if they are still was, or with
	// was nil, whatever they are, else failing with
	// tasklist.ErrNotesChanged.
	SetNotes(t tasks.Task, was *string, notes string) error

	// Reposition moves one task within its list: before the one whose
	// entry's ID is before, or to the end for zero.
	Reposition(t tasks.Task, before int) error
}

// Task screen layout: the filter, the heading, the column headings, then
// one task per row down to the row above the message row. Each task has a
// one-character input field before it for its mark, then its tags and
// title, only to look at (PF1 shows its own screen, which renames it).
const (
	taskFilterRow   = 1
	taskFilterField = "filter"
	taskFilterLabel = "Filter:"
	taskHeaderRow   = 2
	taskColumnRow   = 3
	taskFirstRow    = 4
	taskMarkField   = "mark:"
	taskTitleCol    = 2
	taskMarkMessage = "Mark tasks with X: PF5 moves them, PF6 completes. PF1 shows one, to rename it."
)

// taskPageState is one session's place on a task screen: which tasks it
// shows (view), the page shown, the tasks marked, and those awaiting
// confirmation.
type taskPageState struct {
	// view is the tasklist shown, picked with PF9; nil for the user's
	// tasks.
	view *listView

	page int

	// filter is the text typed in the filter field: when not blank, only
	// the tasks with it in their tags or title are shown.
	filter string

	// marked holds the IDs of the tasks marked, to move or archive.
	marked map[string]bool

	// rowTasks is the ID of the task on each row, from the last screen drawn.
	rowTasks map[int]string

	// confirming are the tasks shown on the confirmation for archiving,
	// awaiting PF4.
	confirming []tasks.Task

	// moving are the tasks marked when PF5 was pressed, for the move-task
	// screen.
	moving []tasks.Task

	// detailsOf is the task whose own screen PF1 asked for.
	detailsOf tasks.Task

	// follow is the ID of the task the cursor goes to, once moved up or down.
	follow string

	// message reports the last key's outcome; isError colors it.
	message string
	isError bool
}

// source is what tp shows and changes: the tasklist it shows, or own,
// the user's tasks (see Config.ownTasks); nil when own is.
func (tp *taskPageState) source(own TaskSource) TaskSource {
	if tp.view != nil {
		return tp.view
	}
	return own
}

// adder adds tasks for tp's add-task screen: to the tasklist it shows, or
// to the lists of the user's tasks, through backend.
func (tp *taskPageState) adder(backend TaskBackend) TaskAdder {
	if tp.view != nil {
		return tp.view
	}
	return backend
}

// taskMarkName is the name of the input field marking t.
func taskMarkName(t tasks.Task) string {
	return taskMarkField + t.ID
}

// taskRows is how many tasks fit on one page of the task screen.
func taskRows(rows int) int {
	return max(rows-2-taskFirstRow, 1)
}

// taskPrefix is t's tags, each in brackets; "" for none.
func taskPrefix(t tasks.Task) string {
	if len(t.Tags) == 0 {
		return ""
	}
	return "[" + strings.Join(t.Tags, "] [") + "]"
}

// taskMatches is whether t is shown for filter: always for a blank one,
// else when its tags or title hold it, whatever its case.
func taskMatches(t tasks.Task, filter string) bool {
	if filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(taskPrefix(t)+" "+t.Title), strings.ToLower(filter))
}

// filterTasks is the tasks in all shown for filter, in order.
func filterTasks(all []tasks.Task, filter string) []tasks.Task {
	if filter == "" {
		return all
	}
	var out []tasks.Task
	for _, t := range all {
		if taskMatches(t, filter) {
			out = append(out, t)
		}
	}
	return out
}

// taskName is t's title quoted, cut to fit in a message.
func taskName(t tasks.Task) string {
	return strconv.Quote(cutRunes(t.Title, 40))
}

// buildTaskList renders one page of the tasks in snap that match tp's
// filter, each with its mark field and its title, and where the cursor
// goes: the first mark field, or the task followed, or with no task shown,
// the filter. page is clamped to the pages that exist, and the page shown
// is returned with the page count.
func buildTaskList(rows, cols int, now time.Time, snap tasks.Snapshot, tp *taskPageState) (screen go3270.Screen, shownPage, totalPages, cursorRow, cursorCol int) {
	all := snap.Tasks
	shown := filterTasks(all, tp.filter)
	perPage := taskRows(rows)
	totalPages = max((len(shown)+perPage-1)/perPage, 1)
	if i := slices.IndexFunc(shown, func(t tasks.Task) bool { return t.ID == tp.follow }); i >= 0 {
		tp.page = i / perPage
	}
	shownPage = min(max(tp.page, 0), totalPages-1)
	start := shownPage * perPage
	pageTasks := shown[start:min(start+perPage, len(shown))]

	var header line
	if tp.view == nil {
		screen = titleFields(cols, "MY TASKS", now)
		header = line{{Content: "TASKS", Color: go3270.Turquoise, Intense: true}}
	} else {
		screen = titleFields(cols, "TASKLIST", now)
		header = line{{Content: tp.view.dest.List, Color: go3270.Turquoise, Intense: true}}
	}
	filterCol := len(taskFilterLabel) + 1
	screen = append(screen,
		go3270.Field{Row: taskFilterRow, Col: 0, Color: go3270.Turquoise, Content: taskFilterLabel},
		go3270.Field{
			Row: taskFilterRow, Col: filterCol, Write: true, Name: taskFilterField, Content: cutRunes(tp.filter, cols-filterCol-2),
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the filter field at the edge of the screen.
		go3270.Field{Row: taskFilterRow, Col: cols - 1},
	)
	// Recurring tasks not yet due are listed, to edit, but not open.
	info := fmt.Sprintf("%d open", len(all)-countFunc(all, func(t tasks.Task) bool { return notYetDue(t, now) }))
	if tp.filter != "" {
		info += fmt.Sprintf(", %d match", len(shown))
	}
	if totalPages > 1 {
		info += fmt.Sprintf(", page %d/%d", shownPage+1, totalPages)
	}
	if n := len(tp.marked); n > 0 {
		info += fmt.Sprintf(", %d marked", n)
	}
	header = append(header, go3270.Field{Content: info, Color: go3270.Blue})
	if tp.view != nil {
		if tag := tp.view.dest.Tag; tag == "" {
			header = append(header, go3270.Field{Content: "(not on your task list)", Color: go3270.Blue})
		} else {
			header = append(header, go3270.Field{Content: "(your tasks tagged [" + tag + "])", Color: go3270.Blue})
		}
	}
	if snap.Err != nil {
		// Some tasks are missing, and this is why.
		header = append(header, go3270.Field{Content: snap.Err.Error(), Color: go3270.Red})
	}
	screen = append(screen, placeLine(taskHeaderRow, cols, header)...)
	// Aligned with a task row: the mark in column 1, and the tags and
	// title from column 3, underlined to the end of the row. A field's highlighting runs on to
	// the next attribute byte, which is the first task row's, at its start;
	// with no tasks there is none, and nothing to head, so no headings.
	if len(pageTasks) > 0 {
		const headings = "S Task"
		screen = append(screen, go3270.Field{
			Row: taskColumnRow, Col: 0, Color: go3270.Turquoise, Highlighting: go3270.Underscore,
			Content: headings + strings.Repeat(" ", max(cols-1-len(headings), 0)),
		})
	}

	tp.rowTasks = map[int]string{}
	cursorRow, cursorCol = taskFilterRow, filterCol+1
	if len(pageTasks) == 0 && tp.filter != "" && len(all) > 0 {
		screen = append(screen, placeLineAt(taskFirstRow, taskTitleCol, cols, line{{Content: "No tasks match the filter.", Color: go3270.Blue}})...)
	}
	for i, t := range pageTasks {
		row := taskFirstRow + i
		tp.rowTasks[row] = t.ID
		mark := ""
		if tp.marked[t.ID] {
			mark = "X"
		}
		screen = append(screen, go3270.Field{
			Row: row, Col: 0, Write: true, Name: taskMarkName(t), Content: mark,
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		})
		if i == 0 || t.ID == tp.follow {
			cursorRow, cursorCol = row, 1
		}
		// With tags, they come first, then the title in a field of its
		// own; with none, the title alone. Both are autoskip, so that the
		// cursor goes on from a mark, once typed, to the next task's.
		prefix := taskPrefix(t)
		titleCol := taskTitleCol
		if prefix != "" {
			titleCol += 1 + len(prefix)
		}
		width := cols - 1 - (titleCol + 1)
		if width < 1 {
			// No room for the title: the prefix alone, cut to fit.
			screen = append(screen, placeLineAt(row, taskTitleCol, cols, line{{Content: prefix, Color: go3270.Turquoise, Autoskip: true}})...)
			continue
		}
		if prefix != "" {
			// A task past due has them, with when it was due, in red, as the
			// dashboard has when.
			tags := go3270.Field{Row: row, Col: taskTitleCol, Content: prefix, Color: go3270.Turquoise, Autoskip: true}
			if r, ok := recurringOf(t); ok && pastDue(r, now) || overdue(t, now) {
				tags.Color, tags.Intense = go3270.Red, true
			}
			screen = append(screen, tags)
		}
		// A recurring task is colored by when it is due, and any other is
		// red once overdue, as on the dashboard.
		color, intense := go3270.Green, true
		if r, ok := recurringOf(t); ok {
			color, intense = recurringColor(r, now)
		} else if overdue(t, now) {
			color = go3270.Red
		}
		screen = append(screen, go3270.Field{
			Row: row, Col: titleCol, Content: truncate(t.Title, width),
			Color: color, Intense: intense, Autoskip: true,
		})
	}
	tp.follow = ""

	message, color := tp.message, go3270.Red
	if !tp.isError {
		color = go3270.Green
		if message == "" {
			message, color = taskMarkMessage, go3270.Blue
		}
	}
	screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: color, Intense: tp.isError}})...)
	screen = append(screen, go3270.Field{
		Row: rows - 1, Col: 0, Color: go3270.Blue,
		Content: truncate(taskListHelp(tp.view == nil), cols-1),
	})
	return screen, shownPage, totalPages, cursorRow, cursorCol
}

// taskListHelp is the task screen's help row: with PF2, for adding a
// recurring task, on the user's own tasks.
func taskListHelp(own bool) string {
	if own {
		return "PF1=Details PF2=Recur PF3=Back PF4=Add PF7=Up PF8=Dn PF9=Lists PF10/11=Reorder"
	}
	return "PF1=Details PF3=Back PF4=Add PF7=Up PF8=Dn PF9=Lists PF10/11=Reorder"
}

// countFunc is how many of ts f is true of.
func countFunc(ts []tasks.Task, f func(tasks.Task) bool) int {
	n := 0
	for _, t := range ts {
		if f(t) {
			n++
		}
	}
	return n
}

// buildTaskConfirm renders the confirmation of archiving the tasks marked.
func buildTaskConfirm(rows, cols int, now time.Time, tp *taskPageState) go3270.Screen {
	ts := tp.confirming
	screen := titleFields(cols, "COMPLETE TASKS", now)
	screen = append(screen, placeLine(taskHeaderRow, cols, line{{
		Content: "Complete " + theseTasks(len(ts)) + "?", Color: go3270.Yellow, Intense: true,
	}})...)
	lines := make([]line, len(ts))
	for i, t := range ts {
		lines[i] = taskLine(t)
	}
	screen = appendConfirmList(screen, rows, cols, lines)
	note := "Tasklist tasks are deleted; recurring tasks come due again."
	switch countFunc(ts, isRecurring) {
	case 0:
		note = "They will be deleted from their tasklists."
	case len(ts):
		note = "They will be marked complete now, and come due again as scheduled."
	}
	screen = append(screen, placeLine(rows-3, cols, line{{Content: note, Color: go3270.Turquoise}})...)
	screen = append(screen, placeLine(rows-2, cols, line{{Content: "Press PF4 to complete them, or PF3 to go back.", Color: go3270.White, Intense: true}})...)
	return append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Back PF4=Complete", cols-1)})
}

// theseTasks is "this task", or "these n tasks".
func theseTasks(n int) string {
	if n == 1 {
		return "this task"
	}
	return "these " + countText(n, "task", 0, 1)
}

// appendConfirmList adds lines to a confirmation, from below its heading to
// above the note row, with how many more there are if they do not fit.
func appendConfirmList(screen go3270.Screen, rows, cols int, lines []line) go3270.Screen {
	limit := max(rows-3-(taskHeaderRow+2), 1)
	shown := lines
	if len(shown) > limit {
		shown = shown[:limit-1]
	}
	row := taskHeaderRow + 2
	for _, l := range shown {
		screen = append(screen, placeLineAt(row, taskTitleCol, cols, l)...)
		row++
	}
	if len(shown) < len(lines) {
		screen = append(screen, placeLineAt(row, taskTitleCol, cols, line{{Content: fmt.Sprintf("... and %d more", len(lines)-len(shown)), Color: go3270.Blue}})...)
	}
	return screen
}

// recordMarks takes the marks typed on the page just shown into tp.marked,
// reporting the first entry that is neither X nor blank. Tasks on other
// pages keep their marks.
func (tp *taskPageState) recordMarks(values map[string]string, all []tasks.Task) string {
	if tp.marked == nil {
		tp.marked = map[string]bool{}
	}
	for _, t := range all {
		v, ok := values[taskMarkName(t)]
		if !ok {
			continue
		}
		switch strings.ToUpper(v) {
		case "":
			delete(tp.marked, t.ID)
		case "X":
			tp.marked[t.ID] = true
		default:
			return fmt.Sprintf("%s: type X to mark it, not %q.", taskName(t), v)
		}
	}
	return ""
}

// markedTasks are the open tasks marked, in task order. Marks on tasks no
// longer open are dropped.
func (tp *taskPageState) markedTasks(all []tasks.Task) []tasks.Task {
	var out []tasks.Task
	open := map[string]bool{}
	for _, t := range all {
		open[t.ID] = true
		if tp.marked[t.ID] {
			out = append(out, t)
		}
	}
	for id := range tp.marked {
		if !open[id] {
			delete(tp.marked, id)
		}
	}
	return out
}

// taskListAction is where a key on the task list goes next.
type taskListAction int

const (
	taskListStay      taskListAction = iota // the task list again
	taskListConfirm                         // the confirmation for archiving
	taskListAdd                             // the add-task screen
	taskListMove                            // the move-task screen, for tp.moving
	taskListBrowse                          // the tasklists, to pick one to show
	taskListDetails                         // tp.detailsOf's own screen
	taskListRecurring                       // the recurring task screen, to add one
	taskListLeave                           // back: the dashboard, or from a list, the lists
)

// handleList acts on a key pressed on the task list, returning where to go
// next. The marks typed are kept whatever the key, except PF3, as is the
// filter typed. A changed filter goes back to its first page, in place of
// PF7 or PF8, whose pages were those of the filter before. Marks on tasks
// the filter hides are kept, and act with the rest.
func (tp *taskPageState) handleList(resp go3270.Response, all []tasks.Task, totalPages int, src TaskSource, logf func(string, ...any)) taskListAction {
	tp.message, tp.isError = "", false
	if resp.AID == go3270.AIDPF3 {
		return taskListLeave
	}
	// The field is only sent when it was typed in.
	if v, ok := resp.Values[taskFilterField]; ok && strings.TrimSpace(v) != tp.filter {
		tp.filter, tp.page = strings.TrimSpace(v), 0
		if resp.AID == go3270.AIDPF7 || resp.AID == go3270.AIDPF8 {
			return taskListStay
		}
	}
	if bad := tp.recordMarks(resp.Values, all); bad != "" {
		tp.message, tp.isError = bad, true
		return taskListStay
	}

	switch resp.AID {
	case go3270.AIDPF4:
		return taskListAdd
	case go3270.AIDPF5, go3270.AIDPF6:
		marked := tp.markedTasks(all)
		switch {
		case len(marked) == 0 && resp.AID == go3270.AIDPF5:
			tp.message, tp.isError = "Nothing is marked. Type X beside tasks to move, then press PF5.", true
		case len(marked) == 0:
			tp.message, tp.isError = "Nothing is marked. Type X beside tasks to complete, then press PF6.", true
		case src == nil:
			tp.message, tp.isError = "Changing tasks is not available.", true
		case resp.AID == go3270.AIDPF5 && slices.ContainsFunc(marked, isRecurring):
			tp.message, tp.isError = "Recurring tasks cannot be moved; unmark them first.", true
		case resp.AID == go3270.AIDPF5:
			tp.moving = marked
			return taskListMove
		default:
			tp.confirming = marked
			return taskListConfirm
		}
	case go3270.AIDPF7:
		tp.page = max(tp.page-1, 0)
	case go3270.AIDPF8:
		tp.page = min(tp.page+1, totalPages-1)
	case go3270.AIDPF1:
		if src == nil {
			tp.message, tp.isError = "Task details are not available.", true
			break
		}
		t, bad := tp.target(resp, all, "to see its details", "PF1")
		if bad != "" {
			tp.message, tp.isError = bad, true
			break
		}
		tp.detailsOf = t
		return taskListDetails
	case go3270.AIDPF9:
		if src == nil {
			tp.message, tp.isError = "Viewing other lists is not available.", true
			break
		}
		return taskListBrowse
	case go3270.AIDPF10, go3270.AIDPF11:
		tp.reorder(resp, all, src, logf)
	case go3270.AIDPF2:
		if tp.view != nil {
			tp.message, tp.isError = "Recurring tasks are added from your own tasks: PF3 goes back to them.", true
			break
		}
		return taskListRecurring
	}
	return taskListStay
}

// reorder moves the task marked, or with none marked, the one the cursor
// is on, up one place in its list for PF10, or down one for PF11. Recurring
// tasks stay in the order they come due.
func (tp *taskPageState) reorder(resp go3270.Response, all []tasks.Task, src TaskSource, logf func(string, ...any)) {
	fail := func(msg string) { tp.message, tp.isError = msg, true }
	if src == nil {
		fail("Changing tasks is not available.")
		return
	}
	t, bad := tp.target(resp, all, "to move up or down", "PF10 or PF11")
	if bad != "" {
		fail(bad)
		return
	}

	if isRecurring(t) {
		fail("Recurring tasks are listed in the order they come due.")
		return
	}

	// Its list's tasks, in order.
	var list []tasks.Task
	for _, x := range all {
		if x.Dest.List == t.Dest.List {
			list = append(list, x)
		}
	}
	i := slices.IndexFunc(list, func(x tasks.Task) bool { return x.ID == t.ID })
	up := resp.AID == go3270.AIDPF10
	before, where := 0, "up"
	switch {
	case up && i == 0:
		fail(fmt.Sprintf("%s is already at the top of its list.", taskName(t)))
		return
	case !up && i == len(list)-1:
		fail(fmt.Sprintf("%s is already at the bottom of its list.", taskName(t)))
		return
	case up:
		before = list[i-1].Entry.ID
	default:
		where = "down"
		if i+2 < len(list) {
			before = list[i+2].Entry.ID
		}
	}
	if err := src.Reposition(t, before); err != nil {
		logf("moving task %q %s: %v", t.Title, where, err)
		fail(fmt.Sprintf("%s was not moved: %v", taskName(t), err))
		return
	}
	logf("moved task %q %s", t.Title, where)
	tp.follow = t.ID
	tp.message = fmt.Sprintf("Moved %q %s.", t.Title, where)
}

// target is the task a key acts on: the one marked, or with none marked,
// the one the cursor is on; or why there is none, for doing what with
// which key.
func (tp *taskPageState) target(resp go3270.Response, all []tasks.Task, doing, key string) (t tasks.Task, bad string) {
	switch marked := tp.markedTasks(all); {
	case len(marked) == 1:
		return marked[0], ""
	case len(marked) > 1:
		return t, "Mark only one task " + doing + ", or none and put the cursor on it."
	}
	i := slices.IndexFunc(all, func(x tasks.Task) bool { return x.ID == tp.rowTasks[resp.Row] })
	if i < 0 {
		return t, "Mark a task with X, or put the cursor on one, then press " + key + "."
	}
	return all[i], ""
}

// handleConfirm acts on a key pressed on the confirmation of archiving,
// returning whether to go back to the task list. Only PF4 does it; PF3 goes
// back with the marks kept; any other key leaves the confirmation up.
// Archiving stops at the first task that fails, which stays marked.
func (tp *taskPageState) handleConfirm(resp go3270.Response, src TaskSource, logf func(string, ...any)) (back bool) {
	switch resp.AID {
	case go3270.AIDPF3:
		tp.confirming = nil
		return true
	case go3270.AIDPF4:
	default:
		return false
	}

	n := len(tp.confirming)
	done := 0
	tp.message, tp.isError = "", false
	for _, t := range tp.confirming {
		if err := src.Archive(t); err != nil {
			logf("completing task %q: %v", t.Title, err)
			tp.message = fmt.Sprintf("Completed %d of %d. %s was not completed: %v", done, n, taskName(t), err)
			tp.isError = true
			break
		}
		logf("completed task %q", t.Title)
		delete(tp.marked, t.ID)
		done++
	}
	if !tp.isError {
		tp.message = fmt.Sprintf("Completed %s.", countText(done, "task", 0, 1))
	}
	tp.confirming = nil
	return true
}

// taskSource is what the session's task screen shows and changes; nil for
// nothing.
func (s *session) taskSource() TaskSource {
	return s.tasks.source(s.cfg.ownTasks(s.user))
}

// backToTasks goes back to the task screen, to say what was done there.
func (s *session) backToTasks(said string, isError bool) {
	s.mode, s.tasks.message, s.tasks.isError = modeTasks, said, isError
}

// drawTasks draws the task screen.
func (s *session) drawTasks(now time.Time) frame {
	snap := tasks.Snapshot{Err: errors.New("tasks are not available")}
	if src := s.taskSource(); src != nil {
		snap = src.Snapshot()
	}
	s.shownTasks = snap.Tasks
	var f frame
	f.screen, s.tasks.page, s.totalPages, f.row, f.col = buildTaskList(s.rows, s.cols, now, snap, &s.tasks)
	return f
}

// keyTasks acts on a key on the task screen.
func (s *session) keyTasks(resp go3270.Response) {
	src := s.taskSource()
	fail := func(why string) { s.tasks.message, s.tasks.isError = why, true }
	switch s.tasks.handleList(resp, s.shownTasks, s.totalPages, src, s.logf) {
	case taskListLeave:
		s.mode = modeDashboard
		if s.tasks.view != nil {
			s.mode = modeBrowse // the lists, the one shown still selected
		}
	case taskListConfirm:
		s.mode = modeConfirm
	case taskListAdd:
		if s.taskAdder() == nil {
			fail("Tasklists are not available; PF2 adds a recurring task.")
			return
		}
		s.mode, s.addTask = modeAddTask, addTaskState{}
	case taskListMove:
		s.mode, s.moveTask = modeMoveTask, startMove(src, s.tasks.moving)
	case taskListDetails:
		if r, ok := recurringOf(s.tasks.detailsOf); ok {
			s.mode, s.recurring = modeRecurring, startRecurring(s.cfg.Recurring, s.user.ID, r.ID)
			return
		}
		s.mode, s.entry = modeEntry, startEntry(*s.tasks.detailsOf.Entry)
	case taskListRecurring:
		if s.cfg.Recurring == nil || s.user == nil {
			fail("Recurring tasks are not available.")
			return
		}
		s.mode, s.recurring = modeRecurring, startRecurring(s.cfg.Recurring, s.user.ID, 0)
	case taskListBrowse:
		if s.cfg.Tasklists == nil {
			fail("Tasklists are not available.")
			return
		}
		if s.tasks.view == nil {
			s.ownTasks, s.browse = s.tasks, startBrowse(src)
		}
		s.mode = modeBrowse
	}
}

// drawConfirm draws the confirmation for completing tasks.
func (s *session) drawConfirm(now time.Time) frame {
	return s.confirmFrame(buildTaskConfirm(s.rows, s.cols, now, &s.tasks))
}

// keyConfirm acts on a key on the confirmation for completing tasks.
func (s *session) keyConfirm(resp go3270.Response) {
	if s.tasks.handleConfirm(resp, s.taskSource(), s.logf) {
		s.mode = modeTasks
	}
}
