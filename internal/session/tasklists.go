// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
)

// The tasklists screen (option 6 of SETTINGS) has a list on each row: a
// one-character field (X shows the list's tasks), its tag, another (T makes
// it temporary), then its name, to type over, and blank rows to add lists on.
const (
	tlNoteRow   = 1
	tlHeaderRow = 2
	tlColumnRow = 3
	tlFirstRow  = 4
	tlTagCol    = 2 // the tag's attribute byte, after the X field
	tlTagWidth  = 10
	tlTempCol   = tlTagCol + 1 + tlTagWidth // the T field's attribute byte
	tlNameCol   = tlTempCol + 2             // the name's attribute byte
	tlNameWidth = 30
)

// tasklistsState is one session's tasklists screen. The lists are in
// alphabetical order, and those edited keep the row numbers of the original
// ones until Enter saves every page, which puts them in order again.
type tasklistsState struct {
	// stored is the original lists in the order they are kept in, which is
	// theirs on other screens and is not changed here.
	stored []tasklist.List

	original, edited []tasklist.List
	start, size      int

	// leaveArmed is set by PF3 with edits not saved: a second PF3 leaves.
	leaveArmed bool

	message string
	isError bool
}

// startTasklists begins editing lists, given in the order they are kept in.
func startTasklists(lists []tasklist.List) tasklistsState {
	var c tasklistsState
	c.reset(lists)
	return c
}

// reset shows lists, given in the order they are kept in, as saved.
func (c *tasklistsState) reset(lists []tasklist.List) {
	c.stored = lists
	c.original = slices.SortedStableFunc(slices.Values(lists), func(a, b tasklist.List) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	c.edited = slices.Clone(c.original)
}

// inStoredOrder is the lists as edited, in the order the original ones are
// kept in, then those added.
func (c *tasklistsState) inStoredOrder() []tasklist.List {
	out := make([]tasklist.List, 0, len(c.edited))
	for _, l := range c.stored {
		out = append(out, c.edited[slices.Index(c.original, l)])
	}
	return append(out, c.edited[len(c.original):]...)
}

// tasklistNameField is the name of the name field of the list on row i.
func tasklistNameField(i int) string { return "tlname:" + strconv.Itoa(i) }

// tasklistMarkField is the name of its field for showing it.
func tasklistMarkField(i int) string { return "tlshow:" + strconv.Itoa(i) }

// tasklistTagField is the name of its tag's field.
func tasklistTagField(i int) string { return "tltag:" + strconv.Itoa(i) }

// tasklistTempField is the name of its field for its being temporary.
func tasklistTempField(i int) string { return "tltemp:" + strconv.Itoa(i) }

// unsaved reports whether the lists differ from those saved, the blank rows
// added to fill each page aside.
func (c *tasklistsState) unsaved() bool {
	used := len(c.edited)
	for used > 0 && c.edited[used-1] == (tasklist.List{}) {
		used--
	}
	return !slices.Equal(c.original, c.edited[:used])
}

// build renders the page of tasklists, and where the cursor goes.
func (c *tasklistsState) build(rows, cols int, now time.Time) (go3270.Screen, int, int) {
	screen := titleFields(cols, "TASKLISTS", now)
	c.size = max(1, rows-tlFirstRow-2)
	chosen := 0
	for _, item := range c.edited {
		if item.Name != "" && item.Shown {
			chosen++
		}
	}
	info := countText(chosen, "list", c.start/c.size, max(1, (len(c.edited)+c.size-1)/c.size)) + " chosen"
	if c.unsaved() {
		info += ", not saved"
	}
	screen = append(screen, go3270.Field{Row: tlNoteRow, Color: go3270.Blue, Content: "Type a name on a blank row to add a list; clear one to remove an empty list."})
	screen = append(screen, placeLine(tlHeaderRow, cols, line{{Content: "Lists to show", Color: go3270.Turquoise, Intense: true}, {Content: info, Color: go3270.Blue}})...)
	const headings = "X Tag        T Tasklist"
	screen = append(screen, go3270.Field{Row: tlColumnRow, Color: go3270.Turquoise, Highlighting: go3270.Underscore, Content: headings + strings.Repeat(" ", max(0, cols-1-len(headings)))})
	for j := 0; j < c.size; j++ {
		i, row := c.start+j, tlFirstRow+j
		if i >= len(c.edited) {
			c.edited = append(c.edited, tasklist.List{})
		}
		item := c.edited[i]
		mark, color := "", go3270.Turquoise
		if item.Shown {
			mark, color = "X", go3270.Green
		}
		temp := ""
		if item.Temporary {
			temp = "T"
		}
		if item.Name == "" {
			color = go3270.Red
		}
		screen = append(screen,
			go3270.Field{Row: row, Write: true, Name: tasklistMarkField(i), Content: mark, Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore},
			go3270.Field{Row: row, Col: tlTagCol, Write: true, Name: tasklistTagField(i), Content: item.Tag, Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore},
			go3270.Field{Row: row, Col: tlTempCol, Write: true, Name: tasklistTempField(i), Content: temp, Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore},
			go3270.Field{Row: row, Col: tlNameCol, Write: true, Name: tasklistNameField(i), Content: item.Name, Color: color, Intense: item.Shown, Highlighting: go3270.Underscore},
			go3270.Field{Row: row, Col: tlNameCol + 1 + tlNameWidth})
	}
	screen = appendMessageRows(screen, rows, cols, c.message, c.isError, "X shows a list on MY TASKS; T moves tasks moved to it back at midnight.", "PF3=Back PF7=Up PF8=Down Enter=Save")
	return screen, tlFirstRow, 1
}

// handle acts on a key, returning whether to go back to the settings
// screen: PF7 and PF8 page, Enter saves the lists, and PF3 goes back (a second
// time, with edits not saved).
func (c *tasklistsState) handle(resp go3270.Response, store *tasklist.Store, owner int, logf func(string, ...any)) bool {
	armed := c.leaveArmed
	c.leaveArmed = false
	for i := c.start; i < c.start+c.size; i++ {
		if v, ok := resp.Values[tasklistNameField(i)]; ok {
			c.edited[i].Name = strings.TrimSpace(v)
		}
		if v, ok := resp.Values[tasklistTagField(i)]; ok {
			c.edited[i].Tag = strings.TrimSpace(v)
		}
		if v, ok := resp.Values[tasklistMarkField(i)]; ok {
			c.edited[i].Shown = strings.TrimSpace(v) != ""
		}
		if v, ok := resp.Values[tasklistTempField(i)]; ok {
			c.edited[i].Temporary = strings.TrimSpace(v) != ""
		}
	}
	c.message, c.isError = "", false
	switch resp.AID {
	case go3270.AIDPF3:
		if c.unsaved() && !armed {
			c.leaveArmed = true
			c.message, c.isError = "Not saved: press Enter to save, or PF3 again to leave without saving.", true
			return false
		}
		return true
	case go3270.AIDPF7:
		c.start = max(0, c.start-c.size)
	case go3270.AIDPF8:
		if c.start+c.size < len(c.edited) || c.edited[len(c.edited)-1].Name != "" {
			c.start += c.size
		}
	case go3270.AIDEnter:
		saved := c.inStoredOrder()
		if err := store.SetLists(owner, c.stored, saved); err != nil {
			c.message, c.isError = "Could not save: "+err.Error()+".", true
			return false
		}
		// Blank rows are omitted on disk. Match those saved rows for the next edit.
		saved = slices.DeleteFunc(saved, func(item tasklist.List) bool { return item.Name == "" })
		if !slices.Equal(c.stored, saved) {
			shown := 0
			for _, item := range saved {
				if item.Shown {
					shown++
				}
			}
			logf("saved %s, %d shown", countText(len(saved), "tasklist", 0, 1), shown)
		}
		c.reset(saved)
		c.start = min(c.start, (len(c.edited)-1)/c.size*c.size)
		c.message = "Tasklists saved."
	}
	return false
}

// drawTasklists draws the tasklists screen.
func (s *session) drawTasklists(now time.Time) frame {
	return newFrame(s.tasklists.build(s.rows, s.cols, now))
}

// keyTasklists acts on a key on the tasklists screen.
func (s *session) keyTasklists(resp go3270.Response) {
	if s.tasklists.handle(resp, s.cfg.Tasklists, s.user.ID, s.logf) {
		s.mode = modeSettings
	}
}
