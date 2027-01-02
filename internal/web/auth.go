// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/google"
	"github.com/jmaslak/go-adhd-dash/internal/users"
)

// The sign-in and connect pages, under /google, for a Google calendar:
//
//   - GET "": the sign-in form, or once signed in, the page for connecting;
//   - POST /login: signs in, with the user name and password used on the
//     terminal;
//   - GET /start: sends the browser to Google to allow access;
//   - GET /callback: where it comes back, bringing a code, traded for the
//     user's refresh token, and the state the session began with, so that a
//     page elsewhere cannot send the browser here with an authorization of
//     its own;
//   - POST /logout: signs out.
//
// A sign-in lasts sessionLife, in memory only, kept by a cookie that only
// this site's /google pages get. Forms are posted only from the site itself
// (see sameOrigin), and those posted once signed in carry the session's own
// token too.
const (
	cookieName  = "exec3270_session"
	connectPath = "/google" // where the pages are, under the site's address
	sessionLife = 30 * time.Minute
	authLife    = 10 * time.Minute // for coming back from Google

	// After maxFailures failed sign-ins as one name within failureWindow,
	// that name cannot sign in here until the oldest is that old.
	maxFailures   = 5
	failureWindow = 15 * time.Minute

	googleWait = 30 * time.Second
)

// session is one browser signed in.
type session struct {
	userID  int
	name    string
	csrf    string
	expires time.Time

	// auth is the authorization begun at Google, until it comes back.
	auth        *google.Authorization
	authClient  string // the client it was begun with
	authExpires time.Time
}

// serveConnect serves the pages under /google; path is the request's, with
// no trailing slash.
func (s *Server) serveConnect(w http.ResponseWriter, r *http.Request, path string) {
	site := s.site()
	p := pageFor(site, "Connect your Google calendar")
	p.Canonical = p.Google
	_, gClient, err := s.Users.GoogleClient()
	if err != nil {
		log.Printf("web: reading the users: %v", err)
	}
	switch {
	case site == nil || site.BaseURL == "":
		p.Problem = "This site's public address has not been set yet. An administrator sets it on the terminal's admin menu."
	case gClient == nil:
		p.Problem = "No Google client has been set up yet. An administrator sets one on the terminal's admin menu."
	}

	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	route := strings.TrimPrefix(path, connectPath)
	allowed := map[string]string{"": http.MethodGet, "/login": http.MethodPost, "/start": http.MethodGet, "/callback": http.MethodGet, "/logout": http.MethodPost}
	want, ok := allowed[route]
	switch {
	case !ok:
		http.NotFound(w, r)
		return
	case method != want:
		w.Header().Set("Allow", want)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	case want == http.MethodPost && !sameOrigin(r, p.Home):
		http.Error(w, "forbidden: this form must be sent from "+p.Home, http.StatusForbidden)
		return
	}

	sess, token := s.lookup(r)
	if p.Problem != "" {
		render(w, r, signInPage, p, http.StatusServiceUnavailable)
		return
	}
	if sess == nil && route != "/login" && route != "/logout" {
		if route != "" {
			p.Message, p.IsError = "Your sign-in here has expired, or you have not signed in. Sign in, then try again.", true
		}
		render(w, r, signInPage, p, http.StatusOK)
		return
	}
	switch route {
	case "":
		s.renderConnect(w, r, p, sess, "", false)
	case "/login":
		s.login(w, r, p, site)
	case "/logout":
		if sess != nil && s.csrfOK(r, sess) {
			s.mu.Lock()
			delete(s.sessions, token)
			s.mu.Unlock()
			s.record(audit.Logout, r, sess.name)
			log.Printf("web: %s signed out", sess.name)
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: cookiePath(p.Home), MaxAge: -1, HttpOnly: true, Secure: secure(p.Home), SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, p.Google, http.StatusSeeOther)
	case "/start":
		auth, err := google.Begin(google.Client{ID: gClient.ClientID, Secret: gClient.ClientSecret}, p.Google+"/callback")
		if err != nil {
			s.renderConnect(w, r, p, sess, "Could not begin: "+err.Error(), true)
			return
		}
		s.mu.Lock()
		sess.auth, sess.authClient, sess.authExpires = &auth, gClient.ClientID, s.now().Add(authLife)
		s.mu.Unlock()
		http.Redirect(w, r, auth.URL, http.StatusFound)
	case "/callback":
		s.callback(w, r, p, sess, gClient)
	}
}

// csrfOK reports whether the form posted in r carries sess's own token.
func (s *Server) csrfOK(r *http.Request, sess *session) bool {
	return subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(sess.csrf)) == 1
}

// login checks the user name and password posted, by the terminal's rules:
// the default admin password is refused, and so is a restricted user, who
// has only the calculator, and a new-user account, which only signs users
// up. A name with too many failed sign-ins is refused
// without checking.
func (s *Server) login(w http.ResponseWriter, r *http.Request, p page, site *users.Site) {
	name, password := strings.TrimSpace(r.PostFormValue("name")), r.PostFormValue("password")
	fail := func(reason, message string, count bool) {
		if count {
			s.mu.Lock()
			key := strings.ToLower(name)
			s.failures[key] = append(s.recentFailures(key), s.now())
			n := len(s.failures[key])
			s.mu.Unlock()
			s.record(audit.LoginFailed, r, name, audit.F("try", strconv.Itoa(n)), audit.F("reason", reason))
			log.Printf("web: sign-in as %q failed: %s", name, reason)
		}
		p.Message, p.IsError = message, true
		render(w, r, signInPage, p, http.StatusUnauthorized)
	}
	if name == "" || password == "" {
		fail("", "Type both your user name and your password.", false)
		return
	}
	s.mu.Lock()
	if s.failures == nil {
		s.failures = map[string][]time.Time{}
	}
	recent := s.recentFailures(strings.ToLower(name))
	s.mu.Unlock()
	if len(recent) >= maxFailures {
		wait := recent[0].Add(failureWindow).Sub(s.now()).Round(time.Minute)
		fail("too many failures", fmt.Sprintf("Too many failed sign-ins as %s; try again in %v.", name, max(wait, time.Minute)), false)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), googleWait)
	defer cancel()
	u, ok, err := s.Users.Authenticate(ctx, name, password)
	switch {
	case errors.Is(err, users.ErrBusy):
		fail("", "The server is busy; try again in a moment.", false)
		return
	case err != nil:
		log.Printf("web: sign-in as %q: %v", name, err)
		fail("", "Could not check the password.", false)
		return
	case ok && users.IsDefaultLogin(u.Name, password):
		fail("default password", "Change the default admin password on the terminal first.", true)
		return
	case !ok:
		fail("wrong password", "Wrong user name or password.", true)
		return
	case u.Restricted:
		fail("restricted", "Your account cannot use these pages.", true)
		return
	case u.NewUser:
		fail("new-user account", "Your account cannot use these pages.", true)
		return
	}

	token, err := randomToken()
	if err == nil {
		var csrf string
		if csrf, err = randomToken(); err == nil {
			s.mu.Lock()
			if s.sessions == nil {
				s.sessions = map[string]*session{}
			}
			for t, x := range s.sessions {
				if !s.now().Before(x.expires) {
					delete(s.sessions, t)
				}
			}
			s.sessions[token] = &session{userID: u.ID, name: u.Name, csrf: csrf, expires: s.now().Add(sessionLife)}
			delete(s.failures, strings.ToLower(name))
			s.mu.Unlock()
		}
	}
	if err != nil {
		fail("", "Could not sign you in: "+err.Error(), false)
		return
	}
	s.record(audit.Login, r, u.Name)
	log.Printf("web: %s signed in", u.Name)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: cookiePath(site.BaseURL), MaxAge: int(sessionLife / time.Second),
		HttpOnly: true, Secure: secure(site.BaseURL), SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, p.Google, http.StatusSeeOther)
}

// callback takes the browser back from Google: the code it brings, if it
// carries the state of the authorization this browser's session began,
// is traded for a refresh token, which becomes the user's.
func (s *Server) callback(w http.ResponseWriter, r *http.Request, p page, sess *session, client *users.GoogleClient) {
	q := r.URL.Query()
	s.mu.Lock()
	auth, authClient, expires := sess.auth, sess.authClient, sess.authExpires
	sess.auth = nil // good for one try
	s.mu.Unlock()
	switch {
	case auth == nil || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(auth.State)) != 1 || !s.now().Before(expires):
		s.renderConnect(w, r, p, sess, "That was not from a connection begun here, or it took too long. Connect again.", true)
		return
	case q.Get("error") != "":
		s.renderConnect(w, r, p, sess, "Google did not grant access ("+q.Get("error")+").", true)
		return
	case q.Get("code") == "":
		s.renderConnect(w, r, p, sess, "Google sent no authorization code. Connect again.", true)
		return
	case authClient != client.ClientID:
		s.renderConnect(w, r, p, sess, "The Google client changed meanwhile. Connect again.", true)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), googleWait)
	token, err := auth.Exchange(ctx, google.Client{ID: client.ClientID, Secret: client.ClientSecret}, q.Get("code"))
	cancel()
	if err != nil {
		log.Printf("web: %s: trading Google's code: %v", sess.name, err)
		s.renderConnect(w, r, p, sess, "Google refused the authorization ("+err.Error()+"). Connect again.", true)
		return
	}
	if err := s.Users.ConnectGoogle(sess.userID, client.ClientID, token); err != nil {
		log.Printf("web: %s: saving the Google authorization: %v", sess.name, err)
		s.renderConnect(w, r, p, sess, "Could not save the authorization: "+err.Error(), true)
		return
	}
	log.Printf("web: %s connected a Google calendar", sess.name)
	s.renderConnect(w, r, p, sess, "Connected. Now go back to your terminal to choose which calendars to show.", false)
}

// renderConnect shows the page for connecting sess's user's Google
// calendar.
func (s *Server) renderConnect(w http.ResponseWriter, r *http.Request, p page, sess *session, message string, isError bool) {
	list, gClient, err := s.Users.GoogleClient()
	if err != nil {
		log.Printf("web: reading the users: %v", err)
	}
	if i := slices.IndexFunc(list, func(u users.User) bool { return u.ID == sess.userID }); i >= 0 {
		p.Connected = list[i].Connected(gClient)
	}
	p.Name, p.CSRF, p.Message, p.IsError = sess.name, sess.csrf, message, isError
	status := http.StatusOK
	if isError {
		status = http.StatusBadRequest
	}
	render(w, r, connectPage, p, status)
}

// lookup returns the session the request's cookie names, and its token, or
// nil for none, or one expired or of a user since removed, restricted, or
// made a new-user account.
func (s *Server) lookup(r *http.Request) (*session, string) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, ""
	}
	s.mu.Lock()
	sess := s.sessions[c.Value]
	if sess != nil && !s.now().Before(sess.expires) {
		delete(s.sessions, c.Value)
		sess = nil
	}
	s.mu.Unlock()
	if sess == nil {
		return nil, ""
	}
	list, _, err := s.Users.Load()
	if err != nil {
		return nil, ""
	}
	if i := slices.IndexFunc(list, func(u users.User) bool { return u.ID == sess.userID }); i < 0 || list[i].Restricted || list[i].NewUser {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
		return nil, ""
	}
	return sess, c.Value
}

// recentFailures are the failed sign-ins as key within failureWindow,
// oldest first. The caller holds s.mu.
func (s *Server) recentFailures(key string) []time.Time {
	cutoff := s.now().Add(-failureWindow)
	recent := slices.DeleteFunc(slices.Clone(s.failures[key]), func(t time.Time) bool { return t.Before(cutoff) })
	if len(recent) == 0 {
		delete(s.failures, key)
	} else {
		s.failures[key] = recent
	}
	return recent
}

// record adds a sign-in event to the audit log, marked as from the web,
// with the address the request came from.
func (s *Server) record(event string, r *http.Request, name string, extra ...audit.Field) {
	fields := []audit.Field{audit.F("user", name), audit.F("via", "web"), audit.F("ip", clientIP(r))}
	s.Audit.Record(event, append(fields, extra...)...)
}

// clientIP is the address r came from, for the logs. Any X-Forwarded-For
// header is ignored: the client sets it as it likes, and no proxy here
// vouches for it, so it would put a made-up address in the log.
func clientIP(r *http.Request) string {
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

// sameOrigin reports whether a form posted in r came from the site at home:
// by its Origin header, or failing that its Referer.
func sameOrigin(r *http.Request, home string) bool {
	u, err := url.Parse(home)
	if err != nil || u.Host == "" {
		return false
	}
	want := u.Scheme + "://" + u.Host
	if origin := r.Header.Get("Origin"); origin != "" {
		return strings.EqualFold(origin, want)
	}
	ref, err := url.Parse(r.Header.Get("Referer"))
	return err == nil && strings.EqualFold(ref.Scheme+"://"+ref.Host, want)
}

// cookiePath is the path of the sign-in pages under home, which only they get
// the cookie for.
func cookiePath(home string) string {
	base := ""
	if u, err := url.Parse(home); err == nil {
		base = strings.TrimSuffix(u.Path, "/")
	}
	return base + connectPath
}

// secure reports whether home is reached over HTTPS, so that the cookie is
// to be sent only over it.
func secure(home string) bool {
	return strings.HasPrefix(strings.ToLower(home), "https://")
}

// randomToken is 32 random bytes, base64url encoded.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

var signInPage = mustPage(`
<h1>{{.Title}}</h1>
{{if .Problem}}
<p>{{.Problem}}</p>
{{else}}
<p>Sign in with the user name and password you use on the {{.AppName}}
terminal. Then you can connect your Google calendar, so that your meetings
show on your dashboard.</p>
<div class="notice" role="note"><p><strong>This is not your Google password.</strong>
Use your {{.AppName}} user name and password here, the ones you use on the
terminal. Never type your Google password on this page: Google asks for it
only on its own sign-in page, at <code>accounts.google.com</code>, after you
choose to connect.</p></div>
{{if .Message}}<p class="{{if .IsError}}error{{else}}ok{{end}}">{{.Message}}</p>{{end}}
<form method="post" action="{{.Google}}/login">
<p><label>{{.AppName}} user name<br><input name="name" maxlength="{{maxName}}" autocomplete="username" autocapitalize="none" spellcheck="false" required autofocus></label></p>
<p><label>{{.AppName}} password (not your Google password)<br><input name="password" type="password" autocomplete="current-password" required></label></p>
<p><button type="submit">Sign in</button></p>
</form>
<p class="meta">Signing in sets one cookie, which keeps you signed in on these
pages for {{sessionMinutes}} minutes. See the <a href="{{.Privacy}}">privacy policy</a>.</p>
{{end}}
`)

var connectPage = mustPage(`
<h1>Connect your Google calendar</h1>
<p>Signed in as <strong>{{.Name}}</strong>.</p>
{{if .Message}}<p class="{{if .IsError}}error{{else}}ok{{end}}">{{.Message}}</p>{{end}}
{{if .Connected}}
<p>Your Google calendar is connected. To choose which of its calendars show on
your dashboard, type <code>SETTINGS</code> on the terminal's command line and
choose option 2 (or, if the terminal is showing the steps for connecting,
press Enter there).</p>
<p><a class="button" href="{{.Terminal}}">Go to the terminal</a></p>
<p><a href="{{.Google}}/start">Connect again</a></p>
{{else}}
<p>{{.AppName}} asks Google for read-only access to your calendars, to list
them for you to choose from and to show the events of those you choose. It
never changes a calendar. See the <a href="{{.Privacy}}">privacy policy</a>.</p>
<p><a class="button" href="{{.Google}}/start">Connect your Google calendar</a></p>
<p>Then, on the terminal, type <code>SETTINGS</code> and choose option 2 (or
press Enter on the screen it shows) to choose which calendars to show.</p>
{{end}}
<form method="post" action="{{.Google}}/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><p><button type="submit" class="link">Sign out</button></p></form>
`)
