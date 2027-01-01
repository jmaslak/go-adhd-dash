// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

// Command adhd-dash serves a dashboard to TN3270 (mainframe) terminal
// clients, each user's: the busy light's state, their calendar's next 24
// hours, and their open tasks from Trello. It also drives the busy light,
// Luxafor flags lit by the meetings of the users who control it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the calendar's world clocks, on hosts without zoneinfo

	"github.com/jmaslak/go-adhd-dash/internal/agenda"
	"github.com/jmaslak/go-adhd-dash/internal/audit"
	"github.com/jmaslak/go-adhd-dash/internal/backup"
	"github.com/jmaslak/go-adhd-dash/internal/busy"
	"github.com/jmaslak/go-adhd-dash/internal/certs"
	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/luxafor"
	"github.com/jmaslak/go-adhd-dash/internal/session"
	"github.com/jmaslak/go-adhd-dash/internal/streamdeck"
	"github.com/jmaslak/go-adhd-dash/internal/tasks"
	"github.com/jmaslak/go-adhd-dash/internal/tcpconn"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/weather"
	"github.com/jmaslak/go-adhd-dash/internal/web"
	"github.com/jmaslak/go-adhd-dash/internal/web3270"
)

func main() {
	o, err := parseOptions(flag.CommandLine, os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	if err := run(o); err != nil {
		log.Fatal(err)
	}
}

// run does what o asks: serves until told to shut down, or for the flags
// that do one thing instead, does that. It returns its errors, rather than
// exiting, so that what it started is stopped first.
func run(o options) error {
	// Before any file is moved, as it touches none of them.
	if o.tlsImportCert != "" || o.tlsImportKey != "" {
		return importCert(o.tlsDir, o.tlsDomainFile, o.tlsImportCert, o.tlsImportKey)
	}
	if err := moveOldFiles(o); err != nil {
		return err
	}
	if done, err := maintain(o); done {
		return err
	}
	return serve(o)
}

// serve runs the server until it is told to shut down.
func serve(o options) error {
	// Held while the server runs, so that nothing is restored under it,
	// nor another server started on the same files.
	unlock, err := backup.Lock(o.files().LockPath())
	if errors.Is(err, backup.ErrInUse) {
		return fmt.Errorf("another adhd-dash is using %s", o.dbPath)
	} else if err != nil {
		return err
	}
	defer unlock()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shutdown := session.NewShutdown()

	var auditLog *audit.Log
	if o.auditFile != "" {
		var err error
		if auditLog, err = audit.Open(o.auditFile); err != nil {
			return err
		}
		defer auditLog.Close() //nolint:errcheck
	}

	// Made now, with its first user, rather than when first looked at.
	userStore := users.NewStore(o.usersFile)
	userList, created, err := userStore.Load()
	if err != nil {
		return fmt.Errorf("users: %w", err)
	} else if created {
		log.Printf("created %s with the user %q, password %q: log in with them, and you are asked to change the password before anything else", userStore.Path(), users.FirstName, users.FirstPassword)
	}

	database, err := db.Open(o.dbPath)
	if err != nil {
		return err
	}
	defer database.Close() //nolint:errcheck

	kept, err := openStores(database, o, userList)
	if err != nil {
		return err
	}

	cfg := session.Config{
		Shutdown: shutdown,
		Refresh:  o.refresh, AgendaRefresh: o.agendaRefresh,
		TaskPool:      tasks.NewPool(),
		TrelloBaseURL: o.trelloURL,
		Checklists:    kept.checklists,
		Timers:        kept.timers,
		Recurring:     kept.recurring,
		Tasklists:     kept.tasklists,
		Returns:       kept.returns,
		Backup: func() (string, error) {
			return backup.Create(o.backupDir, o.files(), time.Now())
		},
		Users:        userStore,
		Audit:        auditLog,
		Limits:       session.NewConnLimiter(o.maxConns, o.maxConnsPerIP),
		LoginTimeout: o.loginTimeout,
		Viewers:      session.NewViewers(),
		Activity:     session.NewActivity(),
		Chat:         session.NewChat(),
		PurpleAir:    weather.NewPurpleAirCache(&weather.Client{}),
		Weather: weather.NewCache(&weather.Client{}, func() string {
			key, err := userStore.AirNowKey()
			if err != nil {
				log.Printf("AirNow key: %v", err)
			}
			return key
		}),
	}

	// Tasks moved to a list until midnight are moved back.
	go cfg.RunReturns(ctx, log.Printf)

	// Each user's Google calendars are read while they are in use; a file
	// stands in for them all.
	if o.agendaFile != "" {
		cfg.Agenda = agenda.NewCache(agenda.File{Path: o.agendaFile})
		go cfg.Agenda.Run(ctx, o.agendaRefresh)
	} else {
		cfg.Agendas = agenda.NewPool(ctx, o.agendaRefresh)
	}

	// The busy light: lit by the meetings of the users who control it, read
	// at each decision so that it follows changes to them and their
	// calendars.
	var light busy.Light
	if o.useFlag {
		f := luxafor.New()
		defer f.Close() //nolint:errcheck
		light = f
	}
	// Read from a copy of cfg, which has the users, calendars and tasks by
	// now, as the rest of it is still being filled in while the light is
	// decided and the web pages are served.
	sources := cfg
	indicator := busy.New(light, sources.FlagEvents)
	indicator.External = o.externalRGB
	cfg.Busy, cfg.BusyKeys = indicator, indicator
	go indicator.Run(ctx, busyInterval)

	// The Stream Deck's keys set the light, as the sd program's did.
	deckDone := make(chan struct{})
	if o.useDeck {
		deck := streamdeck.New(streamdeck.BusyButtons(indicator.Key, log.Printf))
		go func() { deck.Run(ctx); close(deckDone) }()
	} else {
		close(deckDone)
	}
	// Everyone else sees a busy state of their own, by the same rules.
	cfg.Personal = busy.NewPersonal(sources.UserMeetings)
	if o.controlPort != 0 {
		addr := net.JoinHostPort(o.host, fmt.Sprint(o.controlPort))
		go func() {
			if err := indicator.ListenControl(ctx, addr); err != nil {
				log.Fatal(err)
			}
		}()
		log.Printf("busy light control port on udp %s", addr)
	}

	// The web pages, over HTTP for a web server in front, which gives
	// their public HTTPS address, set on the admin menu.
	webHandler := &web.Server{Users: userStore, Audit: auditLog, TrelloBaseURL: o.trelloURL,
		Tasks: func(ctx context.Context, u users.User, all bool) any { return sources.APITasks(ctx, u, all) }}
	logRequests := func(h http.Handler) http.Handler { return web.LogRequests(h, nil) }
	if o.httpPort != 0 {
		httpAddr := net.JoinHostPort(o.host, fmt.Sprint(o.httpPort))
		if err := serveHTTP(httpAddr, logRequests(webHandler), shutdown); err != nil {
			return err
		}
		cfg.HTTPListen = "http://" + httpAddr
	}

	// TLS, on while there is a domain, set on the admin menu: certificates
	// got and renewed from Let's Encrypt, the web pages over HTTPS, and the
	// TN3270 port in TLS.
	certMgr, err := certs.New(certs.Config{Dir: o.tlsDir, Email: o.tlsEmail, DirectoryURL: o.tlsACME})
	if err != nil {
		return err
	}
	// The web terminal, made below, is restarted when the domain changes,
	// and reached from the HTTPS site at /3270.
	var webTerm *web3270.Supervisor
	tlsService := certs.NewService(certs.ServiceConfig{
		Manager: certMgr, File: o.tlsDomainFile,
		Host: o.host, HTTPSPort: o.httpsPort, ACMEPort: o.acmeHTTPPort,
		LogRequests: logRequests,
		Web: logRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/3270" || r.URL.Path == "/3270/" {
				if u := webTerm.URL(r.Host); u != "" {
					http.Redirect(w, r, u, http.StatusFound)
					return
				}
			}
			webHandler.ServeHTTP(w, r)
		})),
		OnChange: func() { webTerm.Reconcile() },
	})
	// A domain that cannot be served is not quietly left unencrypted.
	if err := tlsService.Start(); err != nil {
		return fmt.Errorf("tls (to turn it off, remove %s): %w", o.tlsDomainFile, err)
	}
	cfg.TLS = tlsService
	go func() {
		<-shutdown.Done()
		tlsService.Close()
	}()
	// The web terminal: web3270, run here in kiosk mode, locked to a TN3270
	// port of its own on the loopback address (it speaks only unencrypted
	// TN3270), and served over HTTPS through a proxy.
	webTerm = web3270.New(web3270.Config{
		Bin: o.web3270Bin, File: o.web3270File,
		Host: o.host, ProxyPort: o.web3270ProxyPort,
		ListenPort: o.web3270Port, TN3270Port: o.web3270TN3270Port,
		Serve:  func(c net.Conn) { session.Handle(c, cfg) },
		Domain: tlsService.Domain,
		TLS:    certMgr.TN3270Config(),
	})
	// Set before it starts, since its sessions are given cfg.
	cfg.Web3270 = webTerm
	if err := webTerm.Start(); err != nil {
		return fmt.Errorf("web3270 (%s): %w", o.web3270File, err)
	}
	// Stopped before the server ends (below), so that it does not outlive
	// it.
	defer webTerm.Close()

	// SIGTERM (systemctl stop) and SIGINT shut down as the admin menu
	// does: sessions are told, and web3270 is stopped.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, os.Interrupt)
	go func() {
		sig := <-sigs
		log.Printf("shutting down on %v", sig)
		shutdown.Request()
	}()

	// Started once the challenges can be answered, it gets any certificate
	// missing, rather than at the first connection, and says each day how
	// long they have left.
	go certMgr.Watch(ctx, 24*time.Hour, certWarnLeft, log.Printf)

	addr := net.JoinHostPort(o.host, fmt.Sprint(o.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	// A client that vanishes without closing its connection, its network
	// dropping what is sent to it, is disconnected in about a minute
	// rather than the kernel's quarter of an hour or more.
	ln = tcpconn.NewListener(ln, log.Printf)
	if d := tlsService.Domain(); d != "" {
		log.Printf("adhd-dash listening on %s, over TLS for %s", addr, d)
	} else {
		log.Printf("adhd-dash listening on %s", addr)
	}

	// In TLS while it is on, the handshake done in the session, under its
	// negotiation's time limit.
	accept(ln, shutdown, func(conn net.Conn) { session.Handle(tlsService.Wrap(conn), cfg) })

	if n := shutdown.Sessions(); n > 0 {
		log.Printf("shutting down: waiting for %d sessions to disconnect", n)
	}
	shutdown.Wait(shutdownGrace)
	// Stopped, the Stream Deck is blanked; it is given a moment for that.
	cancel()
	select {
	case <-deckDone:
	case <-time.After(2 * time.Second):
	}
	log.Printf("shut down")
	return nil
}

// busyInterval is how often the busy light is decided afresh: often enough
// that it comes on close to two minutes before a meeting.
const busyInterval = 15 * time.Second

// certWarnLeft is how little of a certificate's life left is warned of:
// renewal begins with a third of it left, 30 days of Let's Encrypt's 90,
// and is retried until it works.
const certWarnLeft = 14 * 24 * time.Hour

// shutdownGrace is how long sessions have to say goodbye and disconnect on
// shutdown before their connections are closed under them.
const shutdownGrace = 5 * time.Second

// accept calls handle with each connection to ln, in a goroutine of its
// own, until shutdown, which closes ln.
func accept(ln net.Listener, shutdown *session.Shutdown, handle func(net.Conn)) {
	go func() {
		<-shutdown.Done()
		ln.Close() //nolint:errcheck // ends the loop
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if shutdown.Requested() {
				return
			}
			log.Printf("accept: %v", err)
			continue
		}
		go handle(conn)
	}
}

// serveHTTP serves h at addr over HTTP until shutdown.
func serveHTTP(addr string, h http.Handler, shutdown *session.Shutdown) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("web pages served on http://%s", addr)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("web: %v", err)
		}
	}()
	go func() {
		<-shutdown.Done()
		srv.Close() //nolint:errcheck
	}()
	return nil
}
