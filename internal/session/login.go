// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/bigtext"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// Logins: how many wrong tries a session gets before it is disconnected,
// how long the login screen waits for them unless configured otherwise,
// and how long a try waits for a password check to be free (see
// users.MaxConcurrentHashes) before being told the server is busy.
const (
	loginTries          = 3
	defaultLoginTimeout = 60 * time.Second
	loginCheckWait      = 10 * time.Second
)

// Login screen layout: the banner from loginBannerRow, the prompt, then
// the user name and password.
const (
	loginBannerRow = 2
	loginPromptRow = loginBannerRow + 8
	loginNameRow   = loginPromptRow + 2
	loginPassRow   = loginNameRow + 2
	loginNameLbl   = "User name ===>"
	loginPassLbl   = "Password  ===>"
	loginField     = "user"
	loginPassword  = "password"
	loginWidth     = 30
)

// bannerPart is a piece of the login banner: text, in big characters,
// each row in a color.
type bannerPart struct {
	text   string
	colors [bigtext.Height]go3270.Color
}

// solid is every row of a big character in c.
func solid(c go3270.Color) [bigtext.Height]go3270.Color {
	return [bigtext.Height]go3270.Color{c, c, c, c, c, c, c}
}

// rainbow colors a lowercase character's five rows in bands, as near a
// rainbow as the 3270's colors come: red, yellow, green, turquoise, blue.
// (Its top two rows are blank.)
var rainbow = [bigtext.Height]go3270.Color{
	go3270.Red, go3270.Red, go3270.Red, go3270.Yellow, go3270.Green, go3270.Turquoise, go3270.Blue,
}

// loginBanner is "exec/3270": the name in rainbow bands, the slash in
// white, the number in yellow.
var loginBanner = []bannerPart{
	{"exec", rainbow},
	{"/", solid(go3270.White)},
	{"3270", solid(go3270.Yellow)},
}

// bannerGlyphWidth is how many columns a character takes: its attribute
// byte, its columns, and a space after it.
const bannerGlyphWidth = 1 + bigtext.Width + 1

// bannerChars is how many characters the banner has.
func bannerChars() int {
	n := 0
	for _, p := range loginBanner {
		n += len([]rune(p.text))
	}
	return n
}

// bannerLines are the banner's rows, each character a field of its own
// color.
func bannerLines() []line {
	out := make([]line, bigtext.Height)
	for r := range out {
		for _, p := range loginBanner {
			for _, c := range p.text {
				g, _ := bigtext.Lookup(c)
				out[r] = append(out[r], go3270.Field{Content: g[r] + " ", Color: p.colors[r], Intense: true})
			}
		}
	}
	return out
}

// sessionLUName is the LU name of session id, given to its client
// whatever it asks for.
func sessionLUName(id uint64) string {
	return fmt.Sprintf("AD%06X", id&0xFFFFFF)
}

// sessionLU is the LU name session id goes by: negotiated, the one its
// client was given, or for a client without TN3270E, which negotiates none,
// its own name all the same (sessionLUName), reporting that it was named
// here. That name is never sent to the client; it names the session
// on the activity viewer, in the logs and on its screens.
func sessionLU(negotiated string, id uint64) (lu string, named bool) {
	if negotiated != "" {
		return negotiated, false
	}
	return sessionLUName(id), true
}

// loginState is one session's login screen.
type loginState struct {
	name     string // as typed, drawn again after a wrong try
	failures int
	expires  time.Time // when the screen gives up waiting

	// failReason is why the last try failed, for the audit log.
	failReason string

	// mustChange is set once logged in with the default password, which
	// the user must change before doing anything else.
	mustChange bool

	message string
}

// buildLogin renders the login screen for a session with LU name lu (empty
// for a client without TN3270E), and where the cursor goes: the user name,
// or after a wrong try with one typed, the password.
func buildLogin(rows, cols int, now time.Time, lu string, l *loginState) (screen go3270.Screen, cursorRow, cursorCol int) {
	screen = titleFields(cols, "LOGIN", now)
	bannerCol := max((cols-bannerChars()*bannerGlyphWidth)/2, 0)
	for i, l := range bannerLines() {
		screen = append(screen, placeLineAt(loginBannerRow+i, bannerCol, cols, l)...)
	}
	screen = append(screen, placeLine(loginPromptRow, cols, line{{Content: "Log in to continue.", Color: go3270.White, Intense: true}})...)

	fieldCol := len(loginNameLbl) + 1
	end := min(fieldCol+1+loginWidth, cols-1)
	nameEnd := min(fieldCol+1+users.MaxNameLength, cols-1)
	screen = append(screen,
		go3270.Field{Row: loginNameRow, Col: 0, Color: go3270.Turquoise, Content: loginNameLbl},
		go3270.Field{
			Row: loginNameRow, Col: fieldCol, Write: true, Name: loginField, Content: cutRunes(l.name, users.MaxNameLength),
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		go3270.Field{Row: loginNameRow, Col: nameEnd},
		go3270.Field{Row: loginPassRow, Col: 0, Color: go3270.Turquoise, Content: loginPassLbl},
		go3270.Field{
			Row: loginPassRow, Col: fieldCol, Write: true, Hidden: true, Name: loginPassword,
			Color: go3270.Yellow, Highlighting: go3270.Underscore,
		},
		go3270.Field{Row: loginPassRow, Col: end},
	)

	message, color := l.message, go3270.Red
	if message == "" {
		message, color = "Type your user name and password, then press Enter.", go3270.Blue
	}
	screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: color, Intense: l.message != ""}})...)
	help := "PF3=Disconnect Enter=Log in"
	if lu != "" {
		help += "   LU " + lu
	}
	screen = append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate(help, cols-1)})

	if l.name != "" {
		return screen, loginPassRow, fieldCol + 1
	}
	return screen, loginNameRow, fieldCol + 1
}

// handle acts on a key pressed on the login screen, returning the user
// logged in as, if any, and whether to disconnect: on PF3, or after
// loginTries wrong tries, with farewell saying why.
func (l *loginState) handle(resp go3270.Response, store *users.Store, logf func(string, ...any)) (user *users.User, quit bool, farewell string) {
	l.message = ""
	switch resp.AID {
	case go3270.AIDPF3:
		return nil, true, "Goodbye."
	case go3270.AIDEnter:
	default:
		return nil, false, ""
	}
	l.name = strings.TrimSpace(resp.Values[loginField])
	password := resp.Values[loginPassword]
	if l.name == "" || password == "" {
		l.message = "Type both your user name and your password."
		return nil, false, ""
	}
	if store == nil {
		logf("login as %q refused: no user database", l.name)
		return nil, true, "Logins are not available."
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginCheckWait)
	defer cancel()
	u, ok, err := store.Authenticate(ctx, l.name, password)
	switch {
	case errors.Is(err, users.ErrBusy):
		// Not a wrong try: the password was never checked.
		logf("login as %q: %v", l.name, err)
		l.message = "The server is busy; press Enter to try again."
		return nil, false, ""
	case err != nil:
		logf("login as %q: %v", l.name, err)
		l.message = "Could not check the password: " + err.Error()
		return nil, false, ""
	case ok && users.IsDefaultLogin(u.Name, password):
		// Right, but the default: logged in only to change it.
		logf("logged in as %q with the default password, to change it", u.Name)
		l.mustChange = true
		return &u, false, ""
	case ok:
		logf("logged in as %q", u.Name)
		return &u, false, ""
	default:
		l.failReason, l.message = "wrong password", "Wrong user name or password."
	}
	l.failures++
	logf("login as %q failed (%d of %d): %s", l.name, l.failures, loginTries, l.failReason)
	if l.failures >= loginTries {
		return nil, true, "Too many failed logins. Goodbye."
	}
	return nil, false, ""
}

// buildFarewell is the screen left on a terminal as it is disconnected,
// saying why.
func buildFarewell(cols int, now time.Time, text string) go3270.Screen {
	screen := titleFields(cols, dashboardTitle, now)
	return append(screen, placeLine(2, cols, line{{Content: text, Color: go3270.Yellow, Intense: true}})...)
}

// drawLogin draws the login screen.
func (s *session) drawLogin(now time.Time) frame {
	return newFrame(buildLogin(s.rows, s.cols, now, s.lu, &s.login))
}

// keyLogin acts on a key on the login screen.
func (s *session) keyLogin(resp go3270.Response) {
	failures := s.login.failures
	u, quit, farewell := s.login.handle(resp, s.cfg.Users, s.logf)
	if s.login.failures > failures {
		s.audit(audit.LoginFailed, s.login.name, audit.F("try", strconv.Itoa(s.login.failures)), audit.F("reason", s.login.failReason))
	}
	if u != nil {
		s.audit(audit.Login, u.Name)
	}
	switch {
	case quit:
		s.end(farewell)
	case u != nil:
		s.logIn(*u, s.login.mustChange)
	}
}
