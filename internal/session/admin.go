// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/racingmars/go3270"
)

// The admin menu: its options, one per row, then the option field.
const (
	adminOptionField = "option"
	adminOptionLabel = "Option ===>"
	adminFirstRow    = 4
)

// adminOptions are the admin menu's options, by the number typed to choose
// one.
var adminOptions = []struct{ number, what string }{
	{"1", "Shut down the server"},
	{"2", "Activity viewer: every session, its LU, screen and IP address"},
	{"3", "Clear the chat"},
	{"4", "Users: add, remove, change passwords and admins"},
	{"5", "Google client: what users connect their calendars through"},
	{"6", "Web site: its public address, and who its privacy policy names"},
	{"7", "Trello API key: what users link their Trello accounts through"},
	{"8", "Back up the users and checklists"},
	{"9", "TLS: the domain name, turning on TLS for terminals and HTTPS"},
	{"10", "Web terminal: web3270, a TN3270 terminal in the browser"},
	{"11", "AirNow API key: the air quality measured, for the weather"},
}

// buildAdmin renders the admin menu, with message below the option field,
// in green if ok says it reports something done, and where the cursor goes:
// the option field. sessions is how many are connected.
func buildAdmin(rows, cols int, now time.Time, message string, ok bool, sessions int) (screen go3270.Screen, cursorRow, cursorCol int) {
	screen = titleFields(cols, "ADMIN", now)
	screen = append(screen, placeLine(2, cols, line{
		{Content: "ADMIN MENU", Color: go3270.Turquoise, Intense: true},
		{Content: countText(sessions, "session", 0, 1) + " connected", Color: go3270.Blue},
	})...)
	for i, o := range adminOptions {
		screen = append(screen, placeLine(adminFirstRow+i, cols, line{
			{Content: fmt.Sprintf("%3s", o.number), Color: go3270.White, Intense: true},
			{Content: o.what, Color: go3270.Green},
		})...)
	}

	optionRow, optionCol := rows-3, len(adminOptionLabel)+1
	screen = append(screen,
		go3270.Field{Row: optionRow, Col: 0, Color: go3270.Turquoise, Content: adminOptionLabel},
		go3270.Field{
			Row: optionRow, Col: optionCol, Write: true, Name: adminOptionField,
			Color: go3270.Yellow, Intense: true, Highlighting: go3270.Underscore,
		},
		// Ends the option field after a few columns.
		go3270.Field{Row: optionRow, Col: optionCol + 4},
	)
	switch {
	case message == "":
		screen = append(screen, placeLine(rows-2, cols, line{{Content: "Type an option's number and press Enter.", Color: go3270.Blue}})...)
	case ok:
		screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: go3270.Green}})...)
	default:
		screen = append(screen, placeLine(rows-2, cols, line{{Content: message, Color: go3270.Red, Intense: true}})...)
	}
	screen = append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Back Enter=Select", cols-1)})
	return screen, optionRow, optionCol + 1
}

// adminAction is what a key on the admin menu asks for.
type adminAction int

const (
	adminStay         adminAction = iota // the menu again
	adminLeave                           // the dashboard
	adminShutdown                        // the confirmation for shutting down
	adminActivity                        // the activity viewer
	adminClearChat                       // the confirmation for clearing the chat
	adminUsers                           // the user editor
	adminGoogleClient                    // the Google client
	adminSite                            // the web site
	adminTrelloKey                       // the Trello API key
	adminBackup                          // a backup, made at once
	adminTLS                             // the TLS domain
	adminWebTerm                         // the web terminal
	adminAirNowKey                       // the AirNow API key
)

// adminChoice is what the admin menu's key asks for, and when it is to stay
// because of what was typed, a message saying why.
func adminChoice(resp go3270.Response) (action adminAction, message string) {
	if resp.AID == go3270.AIDPF3 {
		return adminLeave, ""
	}
	if resp.AID != go3270.AIDEnter {
		return adminStay, ""
	}
	switch typed := strings.TrimSpace(resp.Values[adminOptionField]); typed {
	case "":
		return adminStay, ""
	case "1":
		return adminShutdown, ""
	case "2":
		return adminActivity, ""
	case "3":
		return adminClearChat, ""
	case "4":
		return adminUsers, ""
	case "5":
		return adminGoogleClient, ""
	case "6":
		return adminSite, ""
	case "7":
		return adminTrelloKey, ""
	case "8":
		return adminBackup, ""
	case "9":
		return adminTLS, ""
	case "10":
		return adminWebTerm, ""
	case "11":
		return adminAirNowKey, ""
	default:
		return adminStay, fmt.Sprintf("There is no option %q.", typed)
	}
}

// runBackup makes a backup with backup, returning what to say on the
// admin menu, and whether it was made: the archive's name and directory,
// or why it failed.
func runBackup(backup func() (string, error), logf func(string, ...any)) (message string, ok bool) {
	if backup == nil {
		return "This server cannot make backups.", false
	}
	path, err := backup()
	if err != nil {
		logf("backup failed: %v", err)
		return "Backup failed: " + err.Error(), false
	}
	logf("backed up to %s", path)
	return fmt.Sprintf("Backed up to %s in %s.", filepath.Base(path), filepath.Dir(path)), true
}

// buildShutdownConfirm renders the confirmation for shutting the server
// down, which disconnects sessions sessions, this one among them.
func buildShutdownConfirm(rows, cols int, now time.Time, sessions int) go3270.Screen {
	screen := titleFields(cols, "SHUT DOWN", now)
	screen = append(screen, placeLine(2, cols, line{{Content: "Shut down the server?", Color: go3270.Yellow, Intense: true}})...)
	others := countText(max(sessions-1, 0), "other", 0, 1)
	screen = append(screen, placeLine(4, cols, line{{
		Content: "This disconnects this session and " + others + ", finishes any file",
	}})...)
	screen = append(screen, placeLine(5, cols, line{{Content: "being written, and stops the server."}})...)
	screen = append(screen, placeLine(rows-2, cols, line{{Content: "Press PF4 to shut down, or PF3 to go back.", Color: go3270.White, Intense: true}})...)
	return append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Back PF4=Shut down", cols-1)})
}

// buildClearChatConfirm renders the confirmation for clearing the chat,
// which holds n messages.
func buildClearChatConfirm(rows, cols int, now time.Time, n int) go3270.Screen {
	screen := titleFields(cols, "CLEAR CHAT", now)
	screen = append(screen, placeLine(2, cols, line{{Content: "Clear the chat?", Color: go3270.Yellow, Intense: true}})...)
	screen = append(screen, placeLine(4, cols, line{{
		Content: "This deletes " + countText(n, "message", 0, 1) + ", for everyone. It cannot be undone.",
	}})...)
	screen = append(screen, placeLine(rows-2, cols, line{{Content: "Press PF4 to clear it, or PF3 to go back.", Color: go3270.White, Intense: true}})...)
	return append(screen, go3270.Field{Row: rows - 1, Col: 0, Color: go3270.Blue, Content: truncate("PF3=Back PF4=Clear", cols-1)})
}

// shutdownFarewell is left on a terminal disconnected by shutdown.
const shutdownFarewell = "The server is shutting down. Goodbye."

// adminMissing says what this server lacks that action needs; "" for
// nothing.
func (s *session) adminMissing(action adminAction) string {
	switch {
	case action == adminShutdown && s.cfg.Shutdown == nil:
		return "This server cannot be shut down from here."
	case action == adminTLS && s.cfg.TLS == nil:
		return "This server cannot set its TLS domain."
	case action == adminWebTerm && s.cfg.Web3270 == nil:
		return "This server cannot run the web terminal."
	case s.cfg.Users != nil:
		return ""
	}
	switch action {
	case adminUsers:
		return "There is no user database."
	case adminGoogleClient:
		return "There is no user database to keep a Google client in."
	case adminTrelloKey:
		return "There is no user database to keep a Trello API key in."
	case adminSite:
		return "There is no user database to keep the web site's settings in."
	case adminAirNowKey:
		return "There is no user database to keep an AirNow API key in."
	}
	return ""
}

// drawAdmin draws the admin menu.
func (s *session) drawAdmin(now time.Time) frame {
	return newFrame(buildAdmin(s.rows, s.cols, now, s.message, s.messageOK, s.cfg.Shutdown.Sessions()))
}

// keyAdmin acts on a key on the admin menu.
func (s *session) keyAdmin(resp go3270.Response) {
	action, why := adminChoice(resp)
	if missing := s.adminMissing(action); missing != "" {
		s.message = missing
		return
	}
	switch action {
	case adminLeave:
		s.mode = modeDashboard
	case adminShutdown:
		s.mode = modeShutdownConfirm
	case adminUsers:
		s.mode, s.users = modeUsers, usersState{
			checklists: s.cfg.Checklists, timers: s.cfg.Timers, recurring: s.cfg.Recurring,
			tasklists: s.cfg.Tasklists, returns: s.cfg.Returns, trelloBaseURL: s.cfg.TrelloBaseURL,
		}
	case adminGoogleClient:
		s.mode, s.googleClient = modeGoogleClient, googleClientState{}
	case adminTrelloKey:
		s.mode, s.trelloKey = modeTrelloKey, trelloKeyState{}
	case adminSite:
		s.mode, s.site = modeSite, siteState{}
	case adminTLS:
		s.mode, s.tls = modeTLS, tlsState{}
	case adminWebTerm:
		s.mode, s.webTerm = modeWebTerm, webTermState{}
	case adminAirNowKey:
		s.mode, s.airNowKey = modeAirNowKey, airNowKeyState{}
	case adminClearChat:
		s.mode = modeClearChatConfirm
	case adminActivity:
		s.mode, s.activity = modeActivity, activityState{}
	case adminBackup:
		s.message, s.messageOK = runBackup(s.cfg.Backup, s.logf)
	default:
		s.message = why
	}
}

// drawShutdownConfirm draws the confirmation for shutting down.
func (s *session) drawShutdownConfirm(now time.Time) frame {
	return s.confirmFrame(buildShutdownConfirm(s.rows, s.cols, now, s.cfg.Shutdown.Sessions()))
}

// keyShutdownConfirm acts on a key on the confirmation for shutting down.
func (s *session) keyShutdownConfirm(resp go3270.Response) {
	switch resp.AID {
	case go3270.AIDPF3:
		s.mode = modeAdmin
	case go3270.AIDPF4:
		s.logf("shutdown requested")
		s.cfg.Shutdown.Request() // the next redraw says goodbye
	}
}

// drawClearChatConfirm draws the confirmation for clearing the chat.
func (s *session) drawClearChatConfirm(now time.Time) frame {
	return s.confirmFrame(buildClearChatConfirm(s.rows, s.cols, now, s.cfg.Chat.count()))
}

// keyClearChatConfirm acts on a key on the confirmation for clearing the chat.
func (s *session) keyClearChatConfirm(resp go3270.Response) {
	switch resp.AID {
	case go3270.AIDPF3:
		s.mode = modeAdmin
	case go3270.AIDPF4:
		n := s.cfg.Chat.clear()
		s.logf("cleared the chat, %d messages", n)
		s.mode, s.message, s.messageOK = modeAdmin, "Cleared the chat ("+countText(n, "message", 0, 1)+").", true
	}
}
