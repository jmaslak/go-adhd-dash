// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package web

import (
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// maxLoggedPath is the most bytes of a path logged, as a client can send
// one of any length up to the server's limit on headers.
const maxLoggedPath = 200

// longRun is what may be an API key, or most of one, mistyped into the
// wrong place in an address: no address of the site's own has such a run.
var longRun = regexp.MustCompile(`[0-9A-Za-z]{16,}`)

// LogRequests is h with each request to it logged once answered, by logf
// (log.Printf if nil): who from, what for, the status and size of the
// reply, and how long it took. API keys are masked, and that an address had
// a query is shown but not what it was, as it may hold Google's sign-in
// code.
func LogRequests(h http.Handler, logf func(string, ...any)) http.Handler {
	if logf == nil {
		logf = log.Printf
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read first, as a handler may change the request.
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		what := fmt.Sprintf("%s %s %s %s", clientIP(r), scheme, cutBytes(r.Method, 20), loggedPath(r))
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		aborted := true
		// Deferred, so that a request whose handler panics is logged too.
		defer func() {
			status := strconv.Itoa(rec.status)
			switch {
			case aborted:
				status = "aborted"
			case rec.status == 0:
				status = "200" // what is sent for a reply never written to
			}
			user := ""
			if rec.user != "" {
				user = fmt.Sprintf(" user=%q", rec.user)
			}
			logf("web: %s %s %dB %s%s", what, status, rec.size, time.Since(start).Round(time.Millisecond), user)
		}()
		h.ServeHTTP(rec, r)
		aborted = false
	})
}

// loggedPath is r's path as it is logged: quoted, so that nothing in it can
// pass for another line or field, and without what is secret.
func loggedPath(r *http.Request) string {
	path := r.URL.Path
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if !strings.EqualFold(p, "api") {
			continue
		}
		for j := i + 1; j < len(parts); j++ {
			// Any but the address's own last word may be a key.
			if parts[j] != "" && (j == i+1 || "/"+parts[j] != apiTasks) {
				parts[j] = "***"
			}
		}
		break
	}
	path = cutBytes(longRun.ReplaceAllString(strings.Join(parts, "/"), "***"), maxLoggedPath)
	if r.URL.RawQuery != "" {
		path += "?..."
	}
	return strconv.QuoteToASCII(path)
}

// cutBytes is s, cut short if it is longer than n bytes.
func cutBytes(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// recorder is a ResponseWriter that notes what is sent, for LogRequests.
type recorder struct {
	http.ResponseWriter
	status int // 0 until sent
	size   int64
	user   string // whose API key it was
}

func (r *recorder) WriteHeader(status int) {
	// Those under 200 come before the reply's own.
	if r.status == 0 && status >= 200 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.size += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the writer beneath.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
