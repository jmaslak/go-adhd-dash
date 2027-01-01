// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/jmaslak/go-adhd-dash/internal/users"
)

func TestLogRequests(t *testing.T) {
	store := newStore(t, nil)
	key := users.NewAPIKey()
	if err := store.SetAPIKey(1, key); err != nil {
		t.Fatal(err)
	}
	var lines []string
	h := LogRequests(&Server{Users: store, Tasks: func(context.Context, users.User, bool) any { return "tasks" }},
		func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) })
	for _, c := range []struct{ method, path, query, want string }{
		{"GET", "/", "", `GET "/" 200 [1-9]\d*B \S+$`},
		{"GET", "/none", "", `GET "/none" 404 `},
		{"POST", "/privacy", "", `POST "/privacy" 405 `},
		{"POST", "/google/login", "", `POST "/google/login" 403 `},
		{"GET", "/api/" + key + "/tasks", "", `GET "/api/\*\*\*/tasks" 200 8B \S+ user="admin"$`},
		{"GET", "/api/" + key + "/tasks", "all=maybe", `GET "/api/\*\*\*/tasks\?\.\.\." 400 \d+B \S+ user="admin"$`},
		{"GET", "/api/wrong/tasks", "", `GET "/api/\*\*\*/tasks" 404 \d+B \S+$`},
		// A key mistyped, or in the wrong place.
		{"GET", "/api/" + key, "", `GET "/api/\*\*\*" 404 `},
		{"GET", "//API//" + key[:9] + "/x/tasks", "", `"//API//\*\*\*/\*\*\*/tasks" 404 `},
		{"GET", "/apis/" + key + "/tasks", "", `"/apis/\*\*\*/tasks" 404 `},
		{"GET", "/" + strings.ToUpper(key), "", `"/\*\*\*" 404 `},
		{"GET", "/none", "code=secret", `"/none\?\.\.\." 404 `},
		{"GET", "/a\nweb: forged \u2603", "", `"/a\\nweb: forged \\u2603" 404 `},
		{"GET", "/" + strings.Repeat("a-", 500), "", `"/(a-){99}a\.\.\." 404 `},
	} {
		lines = nil
		r := httptest.NewRequest(c.method, "/", nil)
		r.URL = &url.URL{Path: c.path, RawQuery: c.query}
		r.RemoteAddr = "192.0.2.7:1234"
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		h.ServeHTTP(httptest.NewRecorder(), r)
		// The other lines a handler logs do not come here.
		if len(lines) != 1 || !regexp.MustCompile(`^web: 192\.0\.2\.7 http `).MatchString(lines[0]) || !regexp.MustCompile(c.want).MatchString(lines[0]) {
			t.Errorf("%s %.60q logged %q, want %s", c.method, c.path, lines, c.want)
		}
		if all := strings.ToLower(strings.Join(lines, "")); strings.Contains(all, key[:9]) || strings.Contains(all, "secret") {
			t.Errorf("logged a secret: %s", all)
		}
	}
}

// TestLogRequestsAborted checks that a request whose handler panics is
// logged, and that one never written to is logged as the 200 it is sent.
func TestLogRequestsAborted(t *testing.T) {
	line := ""
	serve := func(h http.HandlerFunc) {
		defer func() { _ = recover() }()
		LogRequests(h, func(f string, a ...any) { line = fmt.Sprintf(f, a...) }).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	}
	if serve(func(http.ResponseWriter, *http.Request) { panic("no") }); !strings.Contains(line, `"/x" aborted 0B`) {
		t.Errorf("a panic logged %q", line)
	}
	if serve(func(http.ResponseWriter, *http.Request) {}); !strings.Contains(line, `"/x" 200 0B`) {
		t.Errorf("an empty reply logged %q", line)
	}
}
