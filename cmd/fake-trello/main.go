// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Command fake-trello serves a stand-in for the Trello API, with made-up
// boards and cards, for trying out the dashboard's task screens without a
// Trello account (see internal/faketrello). It first readies -users-file
// with a user linked to it, then serves until stopped; point the server's
// -trello-url at it. fake-trello.sh runs both.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/faketrello"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:3298", "address to serve the fake Trello API on")
	usersFile := flag.String("users-file", "", "users file to ready with a user linked to the fake (empty: leave alone)")
	user := flag.String("user", "demo", "the user -users-file is readied with")
	password := flag.String("password", "dashdemo", "that user's password")
	quiet := flag.Bool("quiet", false, "do not log each request")
	flag.Parse()

	if *usersFile != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		err := faketrello.Seed(ctx, *usersFile, *user, *password)
		cancel()
		if err != nil {
			log.Fatalf("readying %s: %v", *usersFile, err)
		}
		log.Printf("readied %s: log in as %s, password %s", *usersFile, *user, *password)
	}

	srv := faketrello.New(time.Now())
	if !*quiet {
		srv.Log = log.Printf
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake Trello API on http://%s/", ln.Addr())
	log.Fatal((&http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}).Serve(ln))
}
