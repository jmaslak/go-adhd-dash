// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package session

import (
	"time"

	"github.com/racingmars/go3270"
)

// screenMode is which screen a session shows.
type screenMode int

// The screens a session can show.
const (
	modeDashboard screenMode = iota
	modeCalendar
	modeTasks
	modeConfirm
	modeCalc
	modeChecklist
	modeHelp
	modeAdmin
	modeShutdownConfirm
	modeEntry
	modeAddTask
	modeActivity
	modeTerminateConfirm
	modeChat
	modeClearChatConfirm
	modeUsers
	modeLogin
	modeGoogle
	modeGoogleClient
	modeSite
	modeTrello
	modeTrelloKey
	modePassword
	modeMoveTask
	modeSettings
	modeBrowse
	modeSignup
	modeTimer
	modeTasklists
	modePreferences
	modeTermTest
	modeTaskDetails
	modeRecurring
	modeTLS
	modeWebTerm
	modeWeather
	modeAirNowKey
	modePurpleAir
	modeAPIKey
	modeNotes

	modeCount // how many there are

	noScreen screenMode = -1 // none, before the first is shown
)

// frame is a screen drawn, and where the cursor goes on it.
type frame struct {
	screen   go3270.Screen
	row, col int

	// afresh is set for a screen that cannot be drawn over the one there,
	// even on a timed redraw.
	afresh bool

	// still is set for a live screen that is not to redraw itself this
	// time.
	still bool
}

// newFrame is the frame of what most screens' build functions return.
func newFrame(screen go3270.Screen, row, col int) frame {
	return frame{screen: screen, row: row, col: col}
}

// confirmFrame is the frame of a confirmation, which has nothing to type
// in: the cursor is left at the bottom.
func (s *session) confirmFrame(screen go3270.Screen) frame {
	return frame{screen: screen, row: s.rows - 1}
}

// screenDef is one of the screens.
type screenDef struct {
	name string // as the activity viewer calls it

	// live is set for a screen that redraws itself as time passes, over
	// what is there. The rest are redrawn only when a key is pressed.
	live bool

	draw func(s *session, now time.Time) frame
	key  func(s *session, resp go3270.Response)
}

// screens are the screens, by mode. A new one needs a mode, an entry here,
// and its draw and key methods.
var screens = [modeCount]screenDef{
	modeDashboard:        {name: "Dashboard", live: true, draw: (*session).drawDashboard, key: (*session).keyDashboard},
	modeCalendar:         {name: "Calendar", live: true, draw: (*session).drawCalendar, key: (*session).keyCalendar},
	modeTasks:            {name: "Task list", draw: (*session).drawTasks, key: (*session).keyTasks},
	modeConfirm:          {name: "Complete tasks", draw: (*session).drawConfirm, key: (*session).keyConfirm},
	modeCalc:             {name: "Calculator", draw: (*session).drawCalc, key: (*session).keyCalc},
	modeChecklist:        {name: "Checklists", draw: (*session).drawChecklist, key: (*session).keyChecklist},
	modeHelp:             {name: "Help", draw: (*session).drawHelp, key: (*session).keyHelp},
	modeAdmin:            {name: "Admin menu", draw: (*session).drawAdmin, key: (*session).keyAdmin},
	modeShutdownConfirm:  {name: "Shut down", draw: (*session).drawShutdownConfirm, key: (*session).keyShutdownConfirm},
	modeEntry:            {name: "Tasklist task", draw: (*session).drawEntry, key: (*session).keyEntry},
	modeAddTask:          {name: "Add task", draw: (*session).drawAddTask, key: (*session).keyAddTask},
	modeActivity:         {name: "Activity viewer", live: true, draw: (*session).drawActivity, key: (*session).keyActivity},
	modeTerminateConfirm: {name: "Terminate sessions", draw: (*session).drawTerminateConfirm, key: (*session).keyTerminateConfirm},
	modeChat:             {name: "Chat", live: true, draw: (*session).drawChat, key: (*session).keyChat},
	modeClearChatConfirm: {name: "Clear chat", draw: (*session).drawClearChatConfirm, key: (*session).keyClearChatConfirm},
	modeUsers:            {name: "Users", draw: (*session).drawUsers, key: (*session).keyUsers},
	modeLogin:            {name: "Login", draw: (*session).drawLogin, key: (*session).keyLogin},
	modeGoogle:           {name: "Google calendar", draw: (*session).drawGoogle, key: (*session).keyGoogle},
	modeGoogleClient:     {name: "Google client", draw: (*session).drawGoogleClient, key: (*session).keyGoogleClient},
	modeSite:             {name: "Web site", draw: (*session).drawSite, key: (*session).keySite},
	modeTrello:           {name: "Trello", draw: (*session).drawTrello, key: (*session).keyTrello},
	modeTrelloKey:        {name: "Trello API key", draw: (*session).drawTrelloKey, key: (*session).keyTrelloKey},
	modePassword:         {name: "Change password", draw: (*session).drawPassword, key: (*session).keyPassword},
	modeMoveTask:         {name: "Move tasks", draw: (*session).drawMoveTask, key: (*session).keyMoveTask},
	modeSettings:         {name: "Settings", draw: (*session).drawSettings, key: (*session).keySettings},
	modeBrowse:           {name: "Trello lists", draw: (*session).drawBrowse, key: (*session).keyBrowse},
	modeSignup:           {name: "Sign up", draw: (*session).drawSignup, key: (*session).keySignup},
	modeTimer:            {name: "Timer", live: true, draw: (*session).drawTimer, key: (*session).keyTimer},
	modeTasklists:        {name: "Tasklists", draw: (*session).drawTasklists, key: (*session).keyTasklists},
	modePreferences:      {name: "Preferences", draw: (*session).drawPreferences, key: (*session).keyPreferences},
	modeTermTest:         {name: "Terminal test", draw: (*session).drawTermTest, key: (*session).keyTermTest},
	modeTaskDetails:      {name: "Task details", draw: (*session).drawTaskDetails, key: (*session).keyTaskDetails},
	modeRecurring:        {name: "Recurring task", draw: (*session).drawRecurring, key: (*session).keyRecurring},
	modeTLS:              {name: "TLS", draw: (*session).drawTLS, key: (*session).keyTLS},
	modeWebTerm:          {name: "Web terminal", draw: (*session).drawWebTerm, key: (*session).keyWebTerm},
	modeWeather:          {name: "Weather", live: true, draw: (*session).drawWeather, key: (*session).keyWeather},
	modeAirNowKey:        {name: "AirNow API key", draw: (*session).drawAirNowKey, key: (*session).keyAirNowKey},
	modePurpleAir:        {name: "PurpleAir", draw: (*session).drawPurpleAir, key: (*session).keyPurpleAir},
	modeAPIKey:           {name: "API key", draw: (*session).drawAPIKey, key: (*session).keyAPIKey},
	modeNotes:            {name: "Task notes", draw: (*session).drawNotes, key: (*session).keyNotes},
}

// screenName names the screen a session in mode shows, for the activity
// viewer.
func screenName(mode screenMode, cl *checklistState, calc *calcState) string {
	switch {
	case mode == modeCalc && calc.dbm:
		return "dBm calculator"
	case mode == modeChecklist && cl.open != 0 && cl.openName != "":
		return "Checklist: " + cl.openName
	case mode == modeChecklist && cl.open != 0:
		return "Checklist"
	}
	return screens[mode].name
}
