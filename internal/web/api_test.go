// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jmaslak/go-adhd-dash/internal/users"
)

func TestAPI(t *testing.T) {
	store := newStore(t, nil)
	key := users.NewAPIKey()
	if err := store.SetAPIKey(1, key); err != nil {
		t.Fatal(err)
	}
	asked := 0
	s := &Server{Users: store, Tasks: func(_ context.Context, u users.User, all bool) any {
		asked++
		return map[string]any{"user": u.Name, "all": all}
	}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	fetch := func(method, url string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(method, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() //nolint:errcheck
		body, _ := io.ReadAll(resp.Body)
		return resp, string(body)
	}

	resp, body := fetch(http.MethodGet, APITasksURL(srv.URL+"/", key))
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"user": "admin"`) || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("%s, %v: %s", resp.Status, resp.Header, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(resp.Header.Get("X-Robots-Tag"), "noindex") {
		t.Errorf("headers %v", resp.Header)
	}
	for query, want := range map[string]string{"": "false", "?all=1": "true", "?all=true": "true", "?all=0": "false", "?all=": "false"} {
		if _, body := fetch(http.MethodGet, APITasksURL(srv.URL, key)+query); !strings.Contains(body, `"all": `+want) {
			t.Errorf("%q: %s", query, body)
		}
	}
	if resp, _ := fetch(http.MethodGet, APITasksURL(srv.URL, key)+"?all=maybe"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a bad all: %s", resp.Status)
	}
	asked = 0
	for _, path := range []string{"/api", "/api/", "/api//tasks", "/api/tasks", "/api/" + key, "/api/" + key + "x/tasks", "/api/" + key + "/tasks/1", "/api/x/tasks"} {
		if resp, body := fetch(http.MethodGet, srv.URL+path); resp.StatusCode != http.StatusNotFound || strings.Contains(body, key) {
			t.Errorf("%s: %s, %s", path, resp.Status, body)
		}
	}
	if resp, _ := fetch(http.MethodPost, APITasksURL(srv.URL, key)); resp.StatusCode != http.StatusMethodNotAllowed || asked != 0 {
		t.Errorf("POST: %s, asked %d times", resp.Status, asked)
	}
}
