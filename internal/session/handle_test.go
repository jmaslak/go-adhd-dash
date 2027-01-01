// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/agenda"
	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/busy"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/faketrello"
	"github.com/jmaslak/go-adhd-dash/internal/recurring"
	"github.com/jmaslak/go-adhd-dash/internal/returns"
	"github.com/jmaslak/go-adhd-dash/internal/tasklist"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/timers"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/weather"
)

// The telnet bytes the test terminal needs.
const (
	telnetIAC  = 0xff
	telnetDont = 0xfe
	telnetDo   = 0xfd
	telnetWont = 0xfc
	telnetWill = 0xfb
	telnetSB   = 0xfa
	telnetSE   = 0xf0
	telnetEOR  = 0xef

	optTerminalType = 24
	optTN3270E      = 40
)

// terminal is a 24 by 80 TN3270 terminal, enough of one to drive Handle
// over a connection as a person would: it keeps the screen last sent, types
// into its input fields and presses keys.
type terminal struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader

	chars  [24 * 80]rune
	attrs  [24 * 80]bool // where a field begins
	inputs []int         // the address of each input field's first character, in the order sent
	over   bool          // the last screen was written over the one before, not erased first
	seen   []string
}

// connect starts a session with cfg, returning a terminal connected to it,
// and a channel closed once Handle returns.
func connect(t *testing.T, cfg Config) (*terminal, <-chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		conn, err := ln.Accept()
		ln.Close() //nolint:errcheck
		if err == nil {
			Handle(conn, cfg)
		}
	}()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close() //nolint:errcheck
		<-ended
	})
	return &terminal{t: t, conn: conn, r: bufio.NewReader(conn)}, ended
}

// record reads the next 3270 record sent, answering any telnet negotiation
// before it. It is agreed to, but for TN3270E.
func (c *terminal) record() ([]byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var out []byte
	for {
		b, err := c.r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b != telnetIAC {
			out = append(out, b)
			continue
		}
		cmd, err := c.r.ReadByte()
		if err != nil {
			return nil, err
		}
		switch cmd {
		case telnetIAC:
			out = append(out, telnetIAC)
		case telnetEOR:
			return out, nil
		case telnetDo, telnetWill:
			opt, err := c.r.ReadByte()
			if err != nil {
				return nil, err
			}
			reply := byte(telnetWill)
			switch {
			case opt == optTN3270E && cmd == telnetDo:
				reply = telnetWont
			case opt == optTN3270E:
				reply = telnetDont
			case cmd == telnetWill:
				reply = telnetDo
			}
			c.write(telnetIAC, reply, opt)
		case telnetSB:
			if _, err := c.r.ReadBytes(telnetSE); err != nil {
				return nil, err
			}
			c.write(append(append([]byte{telnetIAC, telnetSB, optTerminalType, 0}, "IBM-3278-2"...), telnetIAC, telnetSE)...)
		}
	}
}

func (c *terminal) write(b ...byte) {
	c.t.Helper()
	if _, err := c.conn.Write(b); err != nil {
		c.t.Fatalf("writing to the session: %v", err)
	}
}

// next reads the next screen sent.
func (c *terminal) next() error {
	c.t.Helper()
	for {
		rec, err := c.record()
		if err != nil {
			return err
		}
		switch {
		case len(rec) == 0:
		case rec[0] == 0xf3:
			// The query for the terminal's size: answered with a key, as by
			// a terminal that does not know it, for 24 by 80.
			c.write(byte(go3270.AIDNone), telnetIAC, telnetEOR)
		case rec[0] == 0x7e && len(rec) == 2: // the erase before the query
		default:
			c.draw(rec)
			return nil
		}
	}
}

// draw shows the screen in rec, a 3270 write command.
func (c *terminal) draw(rec []byte) {
	c.t.Helper()
	c.over = rec[0] == 0xf1
	if !c.over {
		c.chars, c.attrs = [24 * 80]rune{}, [24 * 80]bool{}
	}
	c.inputs = nil
	addr := 0
	field := func(attr byte) {
		c.chars[addr], c.attrs[addr] = 0, true
		addr = (addr + 1) % len(c.chars)
		if attr&0x20 == 0 {
			c.inputs = append(c.inputs, addr)
		}
	}
	for i := 2; i < len(rec); i++ {
		switch rec[i] {
		case 0x11: // set buffer address
			addr = address(rec[i+1], rec[i+2])
			i += 2
		case 0x13: // insert cursor
		case 0x1d: // start field
			field(rec[i+1])
			i++
		case 0x28: // set attribute
			i += 2
		case 0x29: // start field extended
			var attr byte
			n := int(rec[i+1])
			for p := range n {
				if rec[i+2+2*p] == 0xc0 {
					attr = rec[i+3+2*p]
				}
			}
			field(attr)
			i += 1 + 2*n
		default:
			c.chars[addr] = []rune(go3270.Codepage1047().Decode(rec[i : i+1]))[0]
			addr = (addr + 1) % len(c.chars)
		}
	}
	c.seen = append(c.seen, c.text())
}

// address is the screen address sent as two bytes.
func address(hi, lo byte) int {
	if hi&0xc0 == 0 {
		return int(hi)<<8 + int(lo)
	}
	return int(hi&0x3f)<<6 + int(lo&0x3f)
}

// text is the screen shown, a line for each row.
func (c *terminal) text() string {
	var b strings.Builder
	for row := range 24 {
		var l strings.Builder
		for _, r := range c.chars[row*80 : (row+1)*80] {
			if r == 0 {
				r = ' '
			}
			l.WriteRune(r)
		}
		b.WriteString(strings.TrimRight(l.String(), " ") + "\n")
	}
	return b.String()
}

// content is what is in the field whose first character is at start.
func (c *terminal) content(start int) string {
	var out []rune
	for at := start; at < len(c.chars) && !c.attrs[at]; at++ {
		if c.chars[at] != 0 {
			out = append(out, c.chars[at])
		}
	}
	return string(out)
}

// expect reads screens until one has want in it, for a few seconds.
func (c *terminal) expect(want string) {
	c.t.Helper()
	for start := time.Now(); ; {
		if time.Since(start) > 10*time.Second {
			c.t.Fatalf("waiting for %q; the last screen:\n%s", want, c.text())
		}
		if err := c.next(); err != nil {
			c.t.Fatalf("waiting for %q: %v; the last screen:\n%s", want, err, c.text())
		}
		if strings.Contains(c.text(), want) {
			return
		}
	}
}

// press presses a key, with the cursor at the start of the first input
// field, and typed typed in place of what was in the input fields, in turn;
// any beyond those are left as they are.
func (c *terminal) press(aid go3270.AID, typed ...string) {
	c.t.Helper()
	at := 0
	if len(c.inputs) > 0 {
		at = c.inputs[0]
	}
	c.pressAt(at, aid, typed...)
}

// pressAt is press with the cursor at address at.
func (c *terminal) pressAt(at int, aid go3270.AID, typed ...string) {
	c.t.Helper()
	if len(typed) > len(c.inputs) {
		c.t.Fatalf("typing %q, with %d input fields on the screen:\n%s", typed, len(c.inputs), c.text())
	}
	var b bytes.Buffer
	// Addresses below 0x4000 are sent whole, as 14-bit ones.
	b.Write([]byte{byte(aid), byte(at >> 8), byte(at)})
	// Every input field is sent, typed in or not, as go3270 asks for.
	for i, start := range c.inputs {
		var s string
		if i < len(typed) {
			s = typed[i]
		} else {
			s = c.content(start)
		}
		b.Write([]byte{0x11, byte(start >> 8), byte(start)})
		b.Write(go3270.Codepage1047().Encode(s))
	}
	// An address with an X'FF' in it has that doubled, for telnet.
	c.write(append(bytes.ReplaceAll(b.Bytes(), []byte{telnetIAC}, []byte{telnetIAC, telnetIAC}), telnetIAC, telnetEOR)...)
}

// closed checks that the session ended the connection.
func (c *terminal) closed() {
	c.t.Helper()
	if err := c.next(); !errors.Is(err, io.EOF) {
		c.t.Errorf("the connection was not closed: %v\n%s", err, c.text())
	}
}

// step is one key pressed on a terminal, and text on the screen it should
// bring.
type step struct {
	aid   go3270.AID
	typed []string
	want  string
}

// enter is a step typing text in the first input field and pressing Enter.
func enter(text, want string) step { return step{go3270.AIDEnter, []string{text}, want} }

// key is a step pressing a key with nothing typed.
func key(aid go3270.AID, want string) step { return step{aid, nil, want} }

// run takes each step in turn.
func (c *terminal) run(steps ...step) {
	c.t.Helper()
	for _, s := range steps {
		c.press(s.aid, s.typed...)
		c.expect(s.want)
	}
}

// logIn logs in, and waits for want.
func (c *terminal) logIn(name, password, want string) {
	c.t.Helper()
	c.expect("LOGIN")
	c.run(step{go3270.AIDEnter, []string{name, password}, want})
}

// testServer is what sessions share, as main makes it, with everything
// that leaves the machine faked: the users demo (an admin, with Trello
// linked), kiosk (restricted) and door (a new-user account), all with the
// password dashdemo, and admin, with its default one. auditPath is its
// audit log. Screens redraw on their own only every hour.
func testServer(t *testing.T) (cfg Config, auditPath string) {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	usersFile := filepath.Join(dir, "users.json")
	check(faketrello.Seed(ctx, usersFile, "demo", "dashdemo"))
	store := users.NewStore(usersFile)
	check(store.Update(func(list *[]users.User, nextID func() int) error {
		password := (*list)[len(*list)-1].Password
		*list = append(*list, users.User{ID: nextID(), Name: "kiosk", Password: password, Restricted: true})
		*list = append(*list, users.User{ID: nextID(), Name: "door", Password: password, NewUser: true})
		return nil
	}))
	check(store.SetSite(&users.Site{BaseURL: "https://dash.example.com/", Organization: "Example", Contact: "admin@example.com"}))
	check(store.SetGoogleClient(&users.GoogleClient{ClientID: "id", ClientSecret: "secret"}))
	trello := httptest.NewServer(faketrello.New(time.Now()))
	t.Cleanup(trello.Close)
	// No forecasts, nor readings: their screens say so.
	sky := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(sky.Close)
	wx := &weather.Client{ForecastURL: sky.URL, AirQualityURL: sky.URL, GeocodeURL: sky.URL, AirNowURL: sky.URL, PurpleAirURL: sky.URL + "/"}

	database, err := db.Open(filepath.Join(dir, "dash.db"))
	check(err)
	t.Cleanup(func() { database.Close() }) //nolint:errcheck
	checklists, err := checklist.New(database)
	check(err)
	timerStore, err := timers.New(database)
	check(err)
	recurringStore, err := recurring.New(database)
	check(err)
	returnStore, err := returns.New(database)
	check(err)
	auditPath = filepath.Join(dir, "audit.log")
	auditLog, err := audit.Open(auditPath)
	check(err)
	t.Cleanup(func() { auditLog.Close() }) //nolint:errcheck

	light := busy.New(nil, func() ([]agenda.Event, int) { return nil, 1 })
	cfg = Config{
		TaskPool: tasks.NewPool(), TrelloBaseURL: trello.URL + "/",
		Busy: light, BusyKeys: light,
		Agenda:     agenda.NewCache(&staticAgenda{}),
		Checklists: checklists, Timers: timerStore, Recurring: recurringStore,
		Tasklists: &tasklist.Store{Dir: filepath.Join(dir, "tasklists")}, Returns: returnStore,
		Shutdown: NewShutdown(),
		Backup:   func() (string, error) { return "/backups/one.tar.gz", nil },
		Users:    store, Audit: auditLog,
		Chat: NewChat(), Activity: NewActivity(), Viewers: NewViewers(),
		Refresh: time.Hour, AgendaRefresh: time.Hour,
		HTTPListen: "http://localhost:3280",
		TLS:        &fakeTLS{}, Web3270: &fakeWeb3270{bin: "web3270"},
		Weather:   weather.NewCache(wx, func() string { return "" }),
		PurpleAir: weather.NewPurpleAirCache(wx),
	}
	cfg.Personal = busy.NewPersonal(func(id int) []agenda.Event { return cfg.UserMeetings(id) })
	go cfg.Agenda.Run(ctx, time.Hour)

	// The tasks are read before any session looks, so that none shows them
	// still loading.
	list, _, err := store.Load()
	check(err)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		c := cfg.tasksFor(&list[1])
		if c != nil && !c.Snapshot().Fetched.IsZero() && !cfg.Agenda.Snapshot().Fetched.IsZero() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the tasks or agenda were not read")
		}
	}
	return cfg, auditPath
}

// walkScreens goes to every screen a logged-in admin can, and back,
// returning each as it was shown.
func walkScreens(t *testing.T) []string {
	cfg, auditPath := testServer(t)
	c, ended := connect(t, cfg)
	const (
		enterKey = go3270.AIDEnter
		pf1      = go3270.AIDPF1
		pf2      = go3270.AIDPF2
		pf3      = go3270.AIDPF3
		pf4      = go3270.AIDPF4
		pf5      = go3270.AIDPF5
		pf6      = go3270.AIDPF6
		pf7      = go3270.AIDPF7
		pf8      = go3270.AIDPF8
		pf9      = go3270.AIDPF9
		pf10     = go3270.AIDPF10
	)
	dash := "Command ===>"
	c.expect("LOGIN")
	c.run(
		step{enterKey, []string{"demo", "wrong"}, "Wrong user name or password."},
		step{enterKey, []string{"demo", "dashdemo"}, dash},

		// The dashboard, its commands and the command list.
		enter("bogus", `Unknown command "bogus"; type help.`),
		enter("help", "COMMANDS"),
		enter("bogus", `Unknown command "bogus"; type help.`),
		enter("up", dash),
		enter("down", dash),
		enter("refresh", dash),
		key(pf1, "IN MEETING"),
		enter("green", "AVAILABLE"),
		key(pf2, "NOT IN MEETING"),
		enter("?", "COMMANDS"),
		key(pf3, dash),

		// Screens a command away.
		key(pf9, "CALENDAR"),
		key(pf8, "CALENDAR"),
		key(pf7, "CALENDAR"),
		key(pf4, "CALENDAR"),
		key(enterKey, "CALENDAR"),
		key(pf3, dash),
		enter("calc", "CALC"),
		key(pf3, dash),
		enter("dbm", "dBm"),
		key(pf3, dash),
		enter("cl", "CHECKLISTS"),
		key(pf3, dash),
		enter("timer", "TIMER"),
		enter("10m", "PF6=Stop the timer"),
		key(pf3, dash),
		enter("timer", "PF6=Stop the timer"),
		key(pf6, dash),
		enter("wx", "WEATHER"),
		key(pf3, dash),
		enter("chat", "CHAT"),
		enter("hello there", "hello there"),
		key(pf3, dash),

		// The task screens.
		key(pf10, "MY TASKS"),
		key(pf8, "MY TASKS"),
		key(pf7, "MY TASKS"),
		key(pf1, "Mark a task with X"),
		key(pf4, "ADD TASK"),
		key(pf3, "MY TASKS"),
		step{pf1, []string{"", "X"}, "TASK DETAILS"},
		key(pf3, "MY TASKS"),
		step{pf5, []string{"", "X"}, "MOVE TASKS"},
		key(pf3, "MY TASKS"),
		step{pf6, []string{"", "X"}, "COMPLETE TASKS"},
		key(pf4, "Completed 1 task."),
		key(pf2, "RECURRING"),
		key(pf3, "MY TASKS"),
		key(pf9, "Show which list?"),
		enter("X", "TRELLO LIST "),
		key(pf3, "Show which list?"),
		key(pf3, "MY TASKS"),
		key(pf3, dash),

		// The settings, which go back to where each was opened from.
		enter("settings", "SETTINGS"),
		enter("99", "no option"),
		enter("1", "CHANGE PASSWORD"),
		key(pf3, "YOUR SETTINGS"),
		enter("2", "CONNECT GOOGLE CALENDAR"),
		key(pf3, "YOUR SETTINGS"),
		enter("3", "TRELLO LISTS"),
		key(pf3, "YOUR SETTINGS"),
		enter("4", "PREFERENCES"),
		key(pf3, "YOUR SETTINGS"),
		enter("5", "TERMINAL TEST"),
		key(pf3, "YOUR SETTINGS"),
		enter("6", "PURPLEAIR"),
		key(pf3, "YOUR SETTINGS"),
		enter("7", "TASKLISTS"),
		key(pf3, "YOUR SETTINGS"),
		enter("8", "API KEY"),
		key(pf5, "Made your API key."),
		key(pf3, "YOUR SETTINGS"),
		key(pf3, dash),
		enter("google", "CONNECT GOOGLE CALENDAR"),
		key(pf3, dash),
		enter("password", "CHANGE PASSWORD"),
		key(pf3, dash),
		enter("trello", "TRELLO LISTS"),
		key(pf3, dash),

		// The admin menu.
		enter("admin", "ADMIN MENU"),
		enter("99", "There is no option"),
		enter("2", "ACTIVITY"),
		key(pf6, "Nothing is marked."),
		key(pf3, "ADMIN MENU"),
		enter("3", "CLEAR CHAT"),
		key(pf3, "ADMIN MENU"),
		enter("3", "CLEAR CHAT"),
		key(pf4, "Cleared the chat (1 message)."),
		enter("4", "USERS"),
		key(pf3, "ADMIN MENU"),
		enter("5", "GOOGLE CLIENT"),
		key(pf3, "ADMIN MENU"),
		enter("6", "WEB SITE"),
		key(pf3, "ADMIN MENU"),
		enter("7", "TRELLO API KEY"),
		key(pf3, "ADMIN MENU"),
		enter("8", "Backed up to one.tar.gz in /backups."),
		enter("9", "TLS"),
		key(pf3, "ADMIN MENU"),
		enter("10", "WEB TERMINAL"),
		key(pf3, "ADMIN MENU"),
		enter("11", "AIRNOW API KEY"),
		key(pf3, "ADMIN MENU"),
		enter("1", "SHUT DOWN"),
		key(pf3, "ADMIN MENU"),
		key(pf3, dash),
	)
	c.press(pf3)
	c.closed()
	<-ended

	log, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatal(err)
	}
	return append(c.seen, string(log))
}

func TestHandleScreens(t *testing.T) {
	t.Parallel()
	seen := walkScreens(t)
	log := seen[len(seen)-1]
	for _, want := range []string{"wrong password", "LOGIN", "LOGOUT"} {
		if !strings.Contains(log, want) {
			t.Errorf("the audit log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "DISCONNECT") {
		t.Errorf("logging out was logged as a disconnection:\n%s", log)
	}
}

// TestHandleChecklist makes a checklist, and opens it from its row on the dashboard.
func TestHandleChecklist(t *testing.T) {
	t.Parallel()
	cfg, _ := testServer(t)
	c, _ := connect(t, cfg)
	c.logIn("demo", "dashdemo", "Command ===>")
	c.run(enter("cl", "CHECKLISTS"))
	// Named in the last field, the new list's.
	typed := make([]string, len(c.inputs))
	typed[len(typed)-1] = "Morning"
	c.run(step{go3270.AIDEnter, typed, "Morning"})
	// Starred, to be on the dashboard.
	c.run(step{go3270.AIDEnter, []string{"", "*"}, "CHECKLISTS"}, key(go3270.AIDPF3, "Command ===>"))
	// It is after the tasks, on the last page. Entered with the cursor on
	// its row.
	c.run(key(go3270.AIDPF8, "page 2/"), key(go3270.AIDPF8, "Morning"))
	row := 0
	for i, l := range strings.Split(c.text(), "\n") {
		if strings.Contains(l, "Morning") {
			row = i
		}
	}
	if row == 0 {
		t.Fatalf("the checklist is not on the dashboard:\n%s", c.text())
	}
	c.pressAt(row*80+2, go3270.AIDEnter)
	c.expect("CHECKLIST ")
	if got := cfg.Activity.List()[0].Screen; got != "Checklist: Morning" {
		t.Errorf("the activity viewer calls the screen %q", got)
	}
}

// mark is what to type to put x beside the task with title on the screen,
// leaving the other fields as they are.
func (c *terminal) mark(title, x string) []string {
	c.t.Helper()
	for row, l := range strings.Split(c.text(), "\n") {
		if !strings.Contains(l, title) {
			continue
		}
		var typed []string
		for _, start := range c.inputs {
			if start/80 == row {
				return append(typed, x)
			}
			typed = append(typed, c.content(start))
		}
	}
	c.t.Fatalf("there is no task %q to mark:\n%s", title, c.text())
	return nil
}

// TestHandleTasklists makes a tasklist, and edits a task on it, its notes,
// and a Trello card's notes, each going back to the screen it came from.
func TestHandleTasklists(t *testing.T) {
	t.Parallel()
	cfg, _ := testServer(t)
	c, _ := connect(t, cfg)
	const pf1, pf3, pf4 = go3270.AIDPF1, go3270.AIDPF3, go3270.AIDPF4
	c.logIn("demo", "dashdemo", "Command ===>")
	c.run(
		enter("settings", "YOUR SETTINGS"),
		enter("7", "TASKLISTS"),
		step{go3270.AIDEnter, []string{"X", "home", "", "Errands"}, "Tasklists saved."},
		key(pf3, "YOUR SETTINGS"),
		key(pf3, "Command ===>"),
	)
	list, _, err := cfg.Users.Load()
	if err != nil {
		t.Fatal(err)
	}
	demo := list[1].ID
	id, err := cfg.Tasklists.Put(demo, tasklist.Entry{List: "Errands", Title: "Buy stamps"})
	if err != nil {
		t.Fatal(err)
	}

	// It is after the Trello tasks.
	c.run(key(go3270.AIDPF10, "MY TASKS"), key(go3270.AIDPF8, "Buy stamps"))
	c.run(step{pf1, c.mark("Buy stamps", "X"), "TASKLIST TASK"})
	if got := cfg.Activity.List()[0].Screen; got != "Tasklist task" {
		t.Errorf("the activity viewer calls the screen %q", got)
	}
	// What is typed on the task's screen is still there after its notes.
	c.run(
		step{pf4, []string{"Buy many stamps"}, "NOTES"},
		step{pf4, []string{"The round ones"}, "PF4"}, // asks whether to save
		key(pf4, "Saved the notes."),
	)
	for _, want := range []string{"TASKLIST TASK", "Buy many stamps", "The round ones"} {
		if !strings.Contains(c.text(), want) {
			t.Errorf("the task's screen lacks %q after its notes were saved:\n%s", want, c.text())
		}
	}
	c.run(key(go3270.AIDEnter, "Saved the task."))
	e, err := cfg.Tasklists.Get(demo, id)
	if err != nil {
		t.Fatal(err)
	}
	if e.Title != "Buy many stamps" || e.Notes != "The round ones" {
		t.Errorf("the task was saved as %+v", e)
	}

	// A card's notes go back to the card.
	c.run(
		step{go3270.AIDPF7, c.mark("Buy many stamps", " "), "Reply to Dana"},
		step{pf1, []string{"", "X"}, "TASK DETAILS"},
		key(pf4, "NOTES"),
		step{pf4, []string{"Ask Dana first"}, "PF4"},
		key(pf4, "Saved the notes."),
	)
	if !strings.Contains(c.text(), "TASK DETAILS") || !strings.Contains(c.text(), "Ask Dana first") {
		t.Errorf("the card's screen does not have its new notes:\n%s", c.text())
	}
	c.run(key(pf3, "MY TASKS"))
}

// TestHandleAccounts checks where each kind of account lands, and that it
// can go nowhere else.
func TestHandleAccounts(t *testing.T) {
	t.Parallel()
	cfg, auditPath := testServer(t)
	for _, a := range []struct{ name, password, lands, leaves string }{
		{"kiosk", "dashdemo", "CALC", "Logged off. Goodbye."},
		{"door", "dashdemo", "SIGN UP", "Logged off. Goodbye."},
		{"admin", "admin", "You logged in with the default password", "Logged off. Goodbye."},
	} {
		c, ended := connect(t, cfg)
		c.logIn(a.name, a.password, a.lands)
		c.press(go3270.AIDPF3)
		c.expect(a.leaves)
		c.closed()
		<-ended
	}

	// The default password changed, the admin goes on to the dashboard.
	c, _ := connect(t, cfg)
	c.logIn("admin", "admin", "CHANGE PASSWORD")
	c.run(step{go3270.AIDEnter, []string{"admin", "correct horse battery", "correct horse battery"}, "Your password is changed."})

	// The new-user account makes a user, and that is logged.
	c, ended := connect(t, cfg)
	c.logIn("door", "dashdemo", "SIGN UP")
	c.press(go3270.AIDEnter, "pat", "correct horse battery", "correct horse battery")
	c.expect("Made the user pat.")
	c.closed()
	<-ended
	if log, _ := os.ReadFile(auditPath); !strings.Contains(string(log), "pat") {
		t.Errorf("the user made is not in the audit log:\n%s", log)
	}
}

// TestHandleEndings checks each way a session ends other than by logging
// out: what its terminal is left showing, and the reason logged.
func TestHandleEndings(t *testing.T) {
	t.Parallel()
	cfg, auditPath := testServer(t)
	audited := func(want string) {
		t.Helper()
		if log, _ := os.ReadFile(auditPath); !strings.Contains(string(log), want) {
			t.Errorf("the audit log lacks %q:\n%s", want, log)
		}
	}

	c, ended := connect(t, cfg)
	c.expect("LOGIN")
	c.press(go3270.AIDPF3)
	c.expect("Goodbye.")
	c.closed()
	<-ended

	short := cfg
	short.LoginTimeout = 50 * time.Millisecond
	c, ended = connect(t, short)
	c.expect("The login timed out.")
	c.closed()
	<-ended

	// Hung up on.
	c, ended = connect(t, cfg)
	c.logIn("demo", "dashdemo", "Command ===>")
	c.conn.Close() //nolint:errcheck
	<-ended
	audited("connection lost")

	// Terminated by an admin.
	c, ended = connect(t, cfg)
	c.logIn("demo", "dashdemo", "Command ===>")
	cfg.Activity.terminate(cfg.Activity.List()[0].ID)
	c.expect("terminated by an administrator")
	c.closed()
	<-ended
	audited("terminated by an administrator")

	// Shut down from the admin menu, with another session there.
	other, otherEnded := connect(t, cfg)
	other.logIn("kiosk", "dashdemo", "CALC")
	c, ended = connect(t, cfg)
	c.logIn("demo", "dashdemo", "Command ===>")
	c.run(enter("admin", "ADMIN MENU"), enter("1", "SHUT DOWN"), key(go3270.AIDPF4, "shutting down"))
	other.expect("shutting down")
	<-ended
	<-otherEnded
	audited("server shut down")
}

// TestHandleRedraws checks that screens that redraw themselves do, over
// what is there rather than erasing it, and that the rest do not.
func TestHandleRedraws(t *testing.T) {
	t.Parallel()
	cfg, _ := testServer(t)
	cfg.Refresh = time.Second
	c, _ := connect(t, cfg)
	c.logIn("demo", "dashdemo", "Command ===>")
	redraws := func(what string) {
		t.Helper()
		if err := c.next(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if !c.over {
			t.Errorf("%s was erased by its redraw", what)
		}
	}
	redraws("the dashboard")
	for _, s := range []struct{ command, title string }{
		{"cal", "CALENDAR"}, {"chat", "CHAT"}, {"weather", "WEATHER"}, {"timer", "TIMER"},
	} {
		c.run(enter(s.command, s.title))
		if c.over {
			t.Errorf("%s was drawn over the dashboard", s.command)
		}
		redraws(s.command)
		c.run(key(go3270.AIDPF3, "Command ===>"))
	}
	c.run(enter("calc", "CALC"))
	_ = c.conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	if b, err := c.r.Peek(1); err == nil {
		t.Errorf("the calculator redrew itself: %x", b)
	}
}

// TestHandleWakes checks that a dashboard is redrawn at once when the busy
// light changes, and a chat when something is said, long before they would
// redraw on their own.
func TestHandleWakes(t *testing.T) {
	t.Parallel()
	cfg, _ := testServer(t)
	if err := cfg.Users.Update(func(list *[]users.User, _ func() int) error {
		(*list)[1].Flag = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a, _ := connect(t, cfg)
	a.logIn("demo", "dashdemo", "Command ===>")
	if err := cfg.BusyKeys.Key('b'); err != nil {
		t.Fatal(err)
	}
	a.expect("IN MEETING")

	b, _ := connect(t, cfg)
	b.logIn("demo", "dashdemo", "Command ===>")
	a.run(enter("chat", "CHAT"))
	b.run(enter("chat", "CHAT"), enter("hello 1", "hello 1"))
	a.expect("hello 1")
}
