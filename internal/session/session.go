// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Package session drives one TN3270 client connection: telnet negotiation,
// then a dashboard that redraws itself on a timer until the client quits,
// with a calendar screen, a task screen, a calculator and checklists a key
// or a command away.
//
// A session shows one screen at a time, its mode. Each screen is an entry
// in screens, with a method of session's that draws it and one that acts on
// the key pressed on it, both in the screen's own file; run draws and waits
// for keys, whatever the screen.
package session

import (
	"cmp"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync/atomic"
	"time"

	tn3270e "github.com/jmaslak/go-3270e"
	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/racingmars/go3270"
)

// negotiateTimeout bounds telnet and TN3270E negotiation.
const negotiateTimeout = 30 * time.Second

// nextSessionID numbers connections for the log and for LU names.
var nextSessionID atomic.Uint64

// isTimeout reports whether err is the read deadline expiring, meaning it is
// time to redraw.
func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

// session is one client's connection, once negotiated, and everything kept
// for it while it lasts. Only its own goroutine uses it.
type session struct {
	cfg Config
	id  uint64
	lu  string // its LU name

	// raw is the connection as accepted, which the rest of the server wakes
	// or closes; conn is the one to talk to the terminal through.
	raw  net.Conn
	conn net.Conn

	// The terminal: what it said of itself, its size, and the code page
	// text is sent to it in.
	dev        go3270.DevInfo
	rows, cols int
	codepage   go3270.Codepage

	user *users.User // who is logged in; nil until someone is
	mode screenMode  // the screen shown

	// message is shown on the command line, or the menu, until the next
	// key; messageOK says it reports something done.
	message   string
	messageOK bool

	// quit ends the session. How one that was logged in ended is for the
	// audit log: loggedOut, or else disconnected, for endReason.
	quit      bool
	loggedOut bool
	endReason string

	// The screen last sent: which it was, how many pages it had, and
	// whether it was left for the time to redraw it, rather than a key.
	shownMode  screenMode
	totalPages int
	timedOut   bool

	// settingsBack is the screen the user's own settings' screens go back
	// to: the settings screen, if opened from it, else the dashboard.
	settingsBack screenMode

	// What each screen keeps. Most is started afresh as the screen is
	// opened; the calculator's lasts as long as the session, as a
	// calculator's stack does.
	dash         dashboardState
	login        loginState
	calc         calcState
	signup       signupState
	password     passwordState
	calendar     calendarState
	tasks        taskPageState
	checklist    checklistState
	addTask      addTaskState
	moveTask     moveTaskState
	browse       browseState
	timer        timerState
	tasklists    tasklistsState
	preferences  preferencesState
	termTest     termTestState
	taskDetails  taskDetailsState
	entry        entryState
	notes        notesState
	recurring    recurringState
	activity     activityState
	chat         chatState
	users        usersState
	google       googleState
	googleClient googleClientState
	trello       trelloState
	trelloKey    trelloKeyState
	site         siteState
	tls          tlsState
	webTerm      webTermState
	airNowKey    airNowKeyState
	purpleAir    purpleAirState
	apiKey       apiKeyState

	// notesOf is the screen whose task the notes screen edits the notes of,
	// and goes back to: modeTaskDetails or modeEntry.
	notesOf screenMode

	// ownTasks is the task screen of the user's tasks, kept while one of
	// their Trello lists is shown in its place (PF9).
	ownTasks taskPageState

	shownTasks    []tasks.Task      // the task screen's tasks, as last shown
	shownSessions []SessionActivity // the activity viewer's sessions, as last shown
}

// Handle runs the dashboard on one connection until the client disconnects
// or presses PF3, or the server shuts down.
func Handle(rawConn net.Conn, cfg Config) {
	defer rawConn.Close() //nolint:errcheck
	// The caps come first, before any work is done for the connection.
	release := cfg.Limits.admit(rawConn.RemoteAddr())
	if release == nil {
		return
	}
	defer release()
	if !cfg.Shutdown.add(rawConn) {
		return
	}
	defer cfg.Shutdown.remove(rawConn)

	id := nextSessionID.Add(1)
	cfg.Activity.add(id, rawConn, time.Now())
	defer cfg.Activity.remove(id)

	s, err := negotiate(rawConn, cfg, id)
	if err != nil {
		log.Printf("session %d (%s): %v", id, rawConn.RemoteAddr(), err)
		return
	}
	defer s.logf("disconnected")
	defer cfg.Viewers.Set(id, 0)
	cfg.Activity.update(id, func(a *SessionActivity) { a.LU = s.lu })
	// Every session logs in first.
	s.login.expires = time.Now().Add(cmp.Or(max(cfg.LoginTimeout, 0), defaultLoginTimeout))

	defer s.auditEnd()
	defer cfg.Chat.unwatch(id)
	defer s.dash.lights.stop()
	s.run()
}

// negotiate agrees with the client on rawConn how to talk, and returns a
// session with it, numbered id, at the login screen.
func negotiate(rawConn net.Conn, cfg Config, id uint64) (*session, error) {
	// Negotiation reads what the client sends with deadlines of its own,
	// which it clears as it goes; this bounds the whole of it, so that a
	// client cannot hold a connection by stalling partway through.
	watchdog := time.AfterFunc(negotiateTimeout, func() { _ = rawConn.Close() })
	// Whatever LU name a client asks for, it gets one of the session's own.
	neg, err := tn3270e.NegotiateLU(rawConn, func(string) (string, error) {
		return sessionLUName(id), nil
	})
	if !watchdog.Stop() {
		return nil, fmt.Errorf("negotiation took over %v", negotiateTimeout)
	}
	if err != nil {
		return nil, err
	}

	s := &session{
		cfg: cfg, id: id, raw: rawConn, conn: neg.Conn, dev: neg.DevInfo,
		mode: modeLogin, shownMode: noScreen, settingsBack: modeDashboard,
		endReason: "connection lost",
	}
	s.rows, s.cols = s.dev.AltDimensions()
	// Every screen's text is made safe to show in the terminal's code page
	// before it is sent (see sanitizeScreen). go3270 falls back to 1047
	// when the terminal reports none, and so does this.
	if s.codepage = s.dev.Codepage(); s.codepage == nil {
		s.codepage = go3270.Codepage1047()
	}
	var named bool
	if s.lu, named = sessionLU(neg.LUName, id); named {
		s.logf("connected, without TN3270E; named LU %s here", s.lu)
	} else {
		s.logf("connected, LU %s", s.lu)
	}
	return s, nil
}

// run shows the session's screen, and acts on the key pressed on it, until
// the session ends.
func (s *session) run() {
	for !s.quit {
		if resp, ok := s.show(); ok {
			s.message, s.messageOK = "", false
			s.cfg.Activity.update(s.id, func(a *SessionActivity) { a.LastKey = time.Now() })
			screens[s.mode].key(s, resp)
		}
	}
}

// show draws the session's screen and waits for a key, returning it, and
// whether there was one: not if the screen is to be drawn again, or the
// session is over.
func (s *session) show() (resp go3270.Response, ok bool) {
	viewing := 0
	if s.mode == modeChecklist {
		viewing = s.checklist.open
	}
	s.checklist.others = s.cfg.Viewers.Set(s.id, viewing)
	s.reportScreen() // before drawing, so the activity viewer shows its own
	// Before the read deadline is set, so that a wake meant for one screen
	// cannot cut short the wait for a key on another.
	s.watch()

	def := screens[s.mode]
	f := def.draw(s, s.now())
	screen := s.tint(f.screen)

	// A timed redraw of a live screen writes over it without erasing it,
	// and leaves the input fields and the cursor alone, so that a command
	// half typed, the cursor moved to a day not yet picked, or marks typed,
	// survive it.
	opts := go3270.ScreenOpts{
		AltScreen: s.dev, Codepage: s.codepage, CursorRow: f.row, CursorCol: f.col,
	}
	if s.timedOut && !f.afresh && def.live {
		screen, opts.NoClear = fillScreen(screen, s.rows, s.cols), true
	}
	_ = s.conn.SetReadDeadline(s.redrawAt(f))

	// Checked after the deadline is set, so that a shutdown requested since
	// either is seen here or ends the wait for a key at once. A terminated
	// session is the same.
	if s.over() {
		return resp, false
	}
	s.reportScreen() // and after, once a checklist just opened has its name
	if s.stale() {
		return resp, false
	}

	s.shownMode = s.mode
	resp, err := go3270.ShowScreenOpts(sanitizeScreen(screen, s.codepage), nil, s.conn, opts)
	if s.timedOut = isTimeout(err); s.timedOut {
		return resp, false
	}
	if err != nil {
		s.logf("%v", err)
		s.endReason, s.quit = "connection lost: "+err.Error(), true
		return resp, false
	}
	_ = s.conn.SetReadDeadline(time.Time{})
	return resp, true
}

// watch has the session woken for what its screen shows as it happens, and
// for nothing else: messages posted, on the chat, and on the dashboard, a
// change of the user's busy state, which its title row and banner show. It
// is redrawn at once, as on a timed redraw, over the screen, keeping what is
// half typed.
func (s *session) watch() {
	if s.mode == modeChat {
		s.cfg.Chat.watch(s.id, chatName(s.user, s.lu), s.raw)
	} else {
		s.cfg.Chat.unwatch(s.id)
	}
	if s.mode == modeDashboard {
		src, _ := s.cfg.lightFor(s.user)
		s.dash.lights.follow(src, func() { _ = s.raw.SetReadDeadline(time.Now()) })
	} else {
		s.dash.lights.stop()
	}
}

// stale reports whether what the screen shows has changed since it was
// drawn, and before its read deadline was set, and so did not wake the
// session: it is to be drawn again rather than sent.
func (s *session) stale() bool {
	switch {
	case s.mode == modeChat:
		return s.cfg.Chat.latest() != s.chat.shown
	case s.mode == modeDashboard && s.dash.lights.differs(s.dash.busy):
		// Drawn over the screen, keeping what is typed, if the dashboard is
		// what is there; else, as nothing is typed yet, afresh.
		s.timedOut = s.shownMode == modeDashboard
		return true
	}
	return false
}

// redrawAt is when the screen f is redrawn if no key is pressed; zero for
// never, so that it stays as drawn until one is. Redrawing a screen that is
// not live would wipe marks typed on the task screen, a line typed on the
// calculator, or changes typed on a checklist, before they were sent.
func (s *session) redrawAt(f frame) time.Time {
	switch {
	case s.mode == modeLogin:
		return s.login.expires
	case !screens[s.mode].live || f.still:
		return time.Time{}
	case s.mode == modeTimer:
		return s.timer.deadline(time.Now())
	}
	at := nextRedraw(time.Now(), s.cfg.Refresh)
	if s.mode == modeDashboard && !s.dash.timerAt.IsZero() && s.dash.timerAt.Before(at) {
		return s.dash.timerAt
	}
	return at
}

// over ends the session, saying so on the terminal, if the server is
// shutting down, an admin terminated it, or no one logged in in time, and
// reports whether it did.
func (s *session) over() bool {
	switch {
	case s.cfg.Shutdown.Requested():
		s.endReason = "server shut down"
		s.end(shutdownFarewell)
	case s.cfg.Activity.terminated(s.id):
		s.logf("terminated")
		s.endReason = "terminated by an administrator"
		s.end(s.cfg.Activity.farewellFor(s.id))
	case s.mode == modeLogin && !time.Now().Before(s.login.expires):
		s.logf("login timed out")
		s.end("The login timed out. Goodbye.")
	}
	return s.quit
}

// end ends the session, leaving farewell on the terminal.
func (s *session) end(farewell string) {
	screen := s.tint(buildFarewell(s.cols, s.now(), farewell))
	_, _ = go3270.ShowScreenOpts(sanitizeScreen(screen, s.codepage), nil, s.conn, go3270.ScreenOpts{
		AltScreen: s.dev, Codepage: s.codepage, NoResponse: true,
	})
	s.quit = true
}

// logOff ends the session as its user asked, leaving farewell on the
// terminal.
func (s *session) logOff(farewell string) {
	s.logf("logged off")
	s.loggedOut = true
	s.end(farewell)
}

// logIn makes u the session's user. A restricted user has the calculator,
// in either mode, and nothing else; a new-user account has the sign-up
// screen and nothing else. One logged in with the default password has the
// password screen, and nothing else until it is changed.
func (s *session) logIn(u users.User, mustChange bool) {
	s.user, s.mode = &u, modeDashboard
	s.cfg.Activity.update(s.id, func(a *SessionActivity) { a.User = u.Name })
	switch {
	case u.Restricted:
		s.mode, s.calc = modeCalc, calcState{logOff: true}
	case u.NewUser:
		s.mode, s.signup = modeSignup, signupState{}
	}
	if mustChange {
		s.mode, s.password = modePassword, passwordState{forced: true}
	}
}

// now is the time in the user's time zone (see Preferences); the server's
// until someone logs in.
func (s *session) now() time.Time { return time.Now().In(s.cfg.locationFor(s.user)) }

// logf logs something of the session.
func (s *session) logf(format string, args ...any) {
	log.Printf("session %d (%s): %s", s.id, s.raw.RemoteAddr(), fmt.Sprintf(format, args...))
}

// audit records event in the audit log, for the user called name, with
// what is said of every session's events, and then extra.
func (s *session) audit(event, name string, extra ...audit.Field) {
	ip := s.raw.RemoteAddr().String()
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	s.cfg.Audit.Record(event, append([]audit.Field{
		audit.F("user", name), audit.F("lu", s.lu), audit.F("ip", ip), audit.F("session", strconv.FormatUint(s.id, 10)),
	}, extra...)...)
}

// auditEnd records how the session ended, if anyone had logged in: logged
// out, or disconnected, and why.
func (s *session) auditEnd() {
	switch {
	case s.user == nil:
	case s.loggedOut:
		s.audit(audit.Logout, s.user.Name)
	default:
		s.audit(audit.Disconnect, s.user.Name, audit.F("reason", s.endReason))
	}
}

// reportScreen tells the activity viewer which screen the session is on.
func (s *session) reportScreen() {
	name := screenName(s.mode, &s.checklist, &s.calc)
	s.cfg.Activity.update(s.id, func(a *SessionActivity) { a.Screen = name })
}

// tint colors screen's title row for the user's busy state (see lightFor),
// on every screen but the login screen, unless the user is restricted or a
// new-user account.
func (s *session) tint(screen go3270.Screen) go3270.Screen {
	if s.mode == modeLogin || (s.user != nil && (s.user.Restricted || s.user.NewUser)) {
		return screen
	}
	src, _ := s.cfg.lightFor(s.user)
	if color, ok := headerColor(src); ok {
		return tintTitle(screen, s.rows, s.cols, color)
	}
	return screen
}

// ownerOf is the owner of u's checklists and timer: their ID, or zero,
// no one, with no user, who has neither.
func ownerOf(u *users.User) int {
	if u == nil {
		return 0
	}
	return u.ID
}

// nextRedraw is when a screen drawn at now, redrawn every interval (zero
// for a second), is next redrawn: at the next whole multiple of a second,
// just after it, so that the clock's seconds tick evenly.
func nextRedraw(now time.Time, interval time.Duration) time.Time {
	interval = max(interval, time.Second)
	next := now.Add(interval).Truncate(time.Second)
	if !next.After(now) {
		next = next.Add(time.Second)
	}
	return next.Add(5 * time.Millisecond)
}
