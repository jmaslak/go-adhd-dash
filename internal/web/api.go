// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package web

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
)

// The API lets a program a user chooses, such as an AI assistant, read their
// tasks, and nothing else: a GET of api/KEY/tasks, KEY being the user's API
// key. The key is in the address, not a header, as many such programs can
// be given only an address. With ?all=1 it is every task, not only the
// current ones.
const (
	apiPrefix = "/api/"
	apiTasks  = "/tasks"
)

// APITasksURL is the address key's user's tasks are read at, on the site at
// base.
func APITasksURL(base, key string) string {
	return strings.TrimSuffix(base, "/") + apiPrefix + key + apiTasks
}

// serveAPI answers a request under apiPrefix. An address that is not one
// says only that, whether the key or the rest is wrong. The address is
// logged only without the key in it (see LogRequests).
func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request, path string) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Robots-Tag", "noindex, nofollow")
	key, found := strings.CutSuffix(strings.TrimPrefix(path, apiPrefix), apiTasks)
	if !found || key == "" || s.Tasks == nil {
		http.NotFound(w, r)
		return
	}
	u, ok, err := s.Users.APIUser(key)
	if err != nil {
		log.Printf("web: api: reading the users: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if rec, ok := w.(*recorder); ok {
		rec.user = u.Name
	}
	all := false
	if v := r.URL.Query().Get("all"); v != "" {
		if all, err = strconv.ParseBool(v); err != nil {
			http.Error(w, "all is 1 for every task, or 0 for the current ones", http.StatusBadRequest)
			return
		}
	}
	body, err := json.MarshalIndent(s.Tasks(r.Context(), u, all), "", "  ")
	if err != nil {
		log.Printf("web: api: %q's tasks: %v", u.Name, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	header.Set("Content-Type", "application/json; charset=utf-8")
	w.Write(append(body, '\n')) //nolint:errcheck
}
