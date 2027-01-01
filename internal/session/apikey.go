// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"slices"
	"strings"
	"time"

	"github.com/racingmars/go3270"

	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/web"
)

// The API key screen (option 8 of SETTINGS) makes, replaces and removes the
// key in the address another program reads the user's tasks at (see package
// web). The address is shown once, when it is made: only the key's hash is
// kept.
const (
	akStatusRow = 2
	akTextRow   = 4
	akURLRow    = 13
	akURLCol    = 2
)

// akText explains the screen.
var akText = []string{
	"An API key lets another program, such as ChatGPT, read your tasks: give it",
	"the address made here, which has the key in it. It gets the tasks on the",
	"dashboard (not checklists, calendar or a card's notes), and changes nothing.",
	"",
	"Anyone with the address can read them, with no password, until you replace or",
	"remove the key. A program you give it to may keep it, and what it reads.",
	"Add ?all=1 to the address for every task, not only the dashboard's.",
}

// apiKeyState is one session's place on the API key screen.
type apiKeyState struct {
	// url is the address just made, shown until the screen is left.
	url string

	// armed is the key, PF5 or PF6, that pressed again replaces or removes
	// the API key the user has; zero for neither.
	armed go3270.AID

	message string
	isError bool
}

// hasAPIKey reports whether the user with id has an API key in store.
func hasAPIKey(store *users.Store, id int) (bool, error) {
	list, _, err := store.Load()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(list, func(u users.User) bool { return u.ID == id && u.APIKeyHash != "" }), nil
}

// buildAPIKey renders the API key screen for the user called name, who has a
// key if has, or loadErr is why that is not known.
func buildAPIKey(rows, cols int, now time.Time, name string, has bool, loadErr error, k *apiKeyState) go3270.Screen {
	screen := titleFields(cols, "API KEY", now)
	status := go3270.Field{Content: "none set", Color: go3270.Yellow}
	help := "PF3=Back PF5=Make a key"
	switch {
	case loadErr != nil:
		status = go3270.Field{Content: "unknown: " + loadErr.Error(), Color: go3270.Red}
	case has:
		status = go3270.Field{Content: "set", Color: go3270.Green}
		help = "PF3=Back PF5=Replace the key PF6=Remove it"
	}
	screen = append(screen, placeLine(akStatusRow, cols, line{
		{Content: "Your API key", Color: go3270.Turquoise, Intense: true},
		{Content: "(" + name + ")", Color: go3270.Blue},
		status,
	})...)
	for i, t := range akText {
		if t != "" {
			screen = append(screen, placeLine(akTextRow+i, cols, line{{Content: t, Color: go3270.Green}})...)
		}
	}
	if k.url != "" {
		screen = append(screen, placeLine(akURLRow-2, cols, line{{Content: "Copy this now; it is not shown again. If it takes two rows, join them:", Color: go3270.Yellow, Intense: true}})...)
		// Cut anywhere, with nothing added, so that the rows join exactly.
		row := akURLRow
		for part := range slices.Chunk([]rune(k.url), cols-akURLCol-2) {
			screen = append(screen, go3270.Field{Row: row, Col: akURLCol, Content: string(part), Color: go3270.White, Intense: true})
			row++
		}
		if strings.HasPrefix(k.url, "http://") {
			screen = append(screen, placeLine(row+1, cols, line{{Content: "It is not https, so others on the network can read the key and your tasks.", Color: go3270.Red, Intense: true}})...)
		}
	}
	return appendMessageRows(screen, rows, cols, k.message, k.isError, "PF5 makes a key, and shows the address to give the other program.", help)
}

// handle acts on a key on the API key screen for the user u, returning
// whether to go back to the settings screen. PF5 makes a key, and PF6
// removes it; with one set, each asks to be pressed again, as a program
// using it stops working. served is whether the web pages are. The key is
// not logged.
func (k *apiKeyState) handle(resp go3270.Response, store *users.Store, u *users.User, served bool, logf func(string, ...any)) (back bool) {
	armed := k.armed
	k.message, k.isError, k.armed = "", false, 0
	fail := func(message string) bool {
		k.message, k.isError = message, true
		return false
	}
	if resp.AID == go3270.AIDPF3 {
		return true
	}
	if resp.AID != go3270.AIDPF5 && resp.AID != go3270.AIDPF6 {
		return false
	}
	has, err := hasAPIKey(store, u.ID)
	if err != nil {
		return fail("Could not read the users: " + err.Error() + ".")
	}

	if resp.AID == go3270.AIDPF6 {
		if !has {
			return fail("There is no API key to remove.")
		}
		if armed != resp.AID {
			k.armed = resp.AID
			return fail("Programs using the key will stop working. Press PF6 again to remove it.")
		}
		if err := store.SetAPIKey(u.ID, ""); err != nil {
			return fail("Could not remove it: " + err.Error() + ".")
		}
		logf("%q removed their API key", u.Name)
		k.url, k.message = "", "Removed your API key; its address no longer works."
		return false
	}

	site, err := store.Site()
	switch {
	case err != nil:
		return fail("Could not read the web site's settings: " + err.Error() + ".")
	case site == nil || site.BaseURL == "" || !served:
		return fail("The web site, which the tasks are read from, is not set up; ask an admin.")
	case has && armed != resp.AID:
		k.armed = resp.AID
		return fail("The address you have now will stop working. Press PF5 again to replace it.")
	}
	key := users.NewAPIKey()
	if err := store.SetAPIKey(u.ID, key); err != nil {
		return fail("Could not save it: " + err.Error() + ".")
	}
	logf("%q made an API key", u.Name)
	k.url, k.message = web.APITasksURL(site.BaseURL, key), "Made your API key."
	return false
}

// drawAPIKey draws the API key screen.
func (s *session) drawAPIKey(now time.Time) frame {
	has, err := hasAPIKey(s.cfg.Users, s.user.ID)
	return s.confirmFrame(buildAPIKey(s.rows, s.cols, now, s.user.Name, has, err, &s.apiKey))
}

// keyAPIKey acts on a key on the API key screen.
func (s *session) keyAPIKey(resp go3270.Response) {
	if s.apiKey.handle(resp, s.cfg.Users, s.user, s.cfg.webListen() != "", s.logf) {
		s.mode = s.settingsBack
	}
}
