// Copyright (C) 2026-2027 Joelle Maslak
// All Rights Reserved - See License

package main

import (
	"flag"
	"os"
	"path/filepath"
	"time"

	"github.com/jmaslak/go-adhd-dash/internal/backup"
	"github.com/jmaslak/go-adhd-dash/internal/certs"
	"github.com/jmaslak/go-adhd-dash/internal/checklist"
	"github.com/jmaslak/go-adhd-dash/internal/db"
	"github.com/jmaslak/go-adhd-dash/internal/users"
	"github.com/jmaslak/go-adhd-dash/internal/web3270"
)

// options are the command line's flags; parseOptions says what each is for.
type options struct {
	host              string
	port              int
	refresh           time.Duration
	useFlag           bool
	useDeck           bool
	controlPort       int
	externalRGB       string
	agendaFile        string
	dbPath            string
	checklistJSON     string
	usersFile         string
	maxConns          int
	maxConnsPerIP     int
	loginTimeout      time.Duration
	auditFile         string
	trelloURL         string
	agendaRefresh     time.Duration
	httpPort          int
	backupDir         string
	doBackup          bool
	restoreFrom       string
	tlsDomainFile     string
	tlsEmail          string
	tlsDir            string
	tlsACME           string
	tlsImportCert     string
	tlsImportKey      string
	httpsPort         int
	acmeHTTPPort      int
	web3270Bin        string
	web3270File       string
	web3270Port       int
	web3270ProxyPort  int
	web3270TN3270Port int
}

// parseOptions defines the flags on fs and parses args with them.
func parseOptions(fs *flag.FlagSet, args []string) (options, error) {
	var o options
	fs.StringVar(&o.host, "host", "localhost", "address to listen on")
	fs.IntVar(&o.port, "port", 3270, "TCP port to listen on (TLS from the first byte while there is a TLS domain)")
	fs.DurationVar(&o.refresh, "refresh", time.Second, "how often a screen that redraws itself (the dashboard, calendar, chat, activity viewer) is redrawn")
	fs.BoolVar(&o.useFlag, "flag", true, "drive the Luxafor flags attached to this machine as the busy light")
	fs.BoolVar(&o.useDeck, "streamdeck", true, "use a Stream Deck Mini attached to this machine as the busy light's buttons")
	fs.IntVar(&o.controlPort, "control-port", 0, "UDP port, on -host, for go-busy-indicator's busy command to set the busy light (0: none; unauthenticated)")
	fs.StringVar(&o.externalRGB, "externalrgb", "", "command run with red, green and blue arguments (0-255) at each change of the busy light's color")
	fs.StringVar(&o.agendaFile, "agenda-file", "", "show every user the agenda in this JSON file instead of their Google calendars")
	fs.StringVar(&o.dbPath, "db", db.DefaultPath(), "SQLite database the checklists, recurring tasks and each user's timer are kept in")
	fs.StringVar(&o.checklistJSON, "checklist-json", checklist.DefaultJSONPath(), "JSON file checklists were kept in before there was a database, imported into -db at startup, then renamed with .imported added")
	fs.StringVar(&o.usersFile, "users-file", users.DefaultPath(), "JSON file the users are kept in")
	fs.IntVar(&o.maxConns, "max-connections", 64, "most connections open at once (0: no limit)")
	fs.IntVar(&o.maxConnsPerIP, "max-connections-per-ip", 16, "most connections open at once from one address, an IPv6 one by its /64 (0: no limit)")
	fs.DurationVar(&o.loginTimeout, "login-timeout", 60*time.Second, "how long the login screen waits for a login")
	fs.StringVar(&o.auditFile, "audit-log", defaultAuditPath(), "file logins, logouts and disconnections are logged to (empty: none)")
	fs.StringVar(&o.trelloURL, "trello-url", "", "the Trello API's address, for a stand-in such as fake-trello (empty: Trello's own)")
	fs.DurationVar(&o.agendaRefresh, "agenda-refresh", 5*time.Minute, "how often a calendar is read")
	fs.IntVar(&o.httpPort, "http-port", 3280, "TCP port the web pages (home, privacy policy, terms) are served on over HTTP, on -host (0: none)")
	fs.StringVar(&o.backupDir, "backup-dir", backup.DefaultDir(), "directory -backup writes to, and -restore looks in for a file named without a directory")
	fs.BoolVar(&o.doBackup, "backup", false, "back up -users-file and -db into -backup-dir, then exit (safe while the server runs)")
	fs.StringVar(&o.restoreFrom, "restore", "", "restore -users-file and -db from this backup, backing up what it replaces first, then exit (the server must be stopped)")
	fs.StringVar(&o.tlsDomainFile, "tls-domain-file", certs.DefaultDomainFile(), "plain text file the TLS domain, set on the admin menu, is kept in; a domain there turns on TLS on -port and HTTPS on -https-port, with Let's Encrypt certificates")
	fs.StringVar(&o.tlsEmail, "tls-email", "", "contact email given to the certificate authority (empty: none)")
	fs.StringVar(&o.tlsDir, "tls-dir", certs.DefaultDir(), "directory the certificates, their keys and the ACME account key are kept in")
	fs.StringVar(&o.tlsACME, "tls-acme-url", certs.LetsEncryptURL, "the certificate authority's ACME directory")
	fs.StringVar(&o.tlsImportCert, "tls-import-cert", "", "import this certificate chain (PEM), with -tls-import-key, into -tls-dir for the names it is for, then exit")
	fs.StringVar(&o.tlsImportKey, "tls-import-key", "", "the private key (PEM) of -tls-import-cert")
	fs.IntVar(&o.httpsPort, "https-port", 443, "TCP port the web pages are served on over HTTPS, on -host, while there is a TLS domain (0: none); the certificate authority's tls-alpn-01 challenges come to 443")
	fs.IntVar(&o.acmeHTTPPort, "acme-http-port", 80, "TCP port, on -host, answering the certificate authority's http-01 challenges and sending browsers to HTTPS, while there is a TLS domain (0: none)")
	fs.StringVar(&o.web3270Bin, "web3270-bin", "web3270", "moshix's web3270, a TN3270 terminal in the browser, run while enabled on the admin menu and there is a TLS domain (a path, or a name looked for in $PATH)")
	fs.StringVar(&o.web3270File, "web3270-file", web3270.DefaultFile(), "plain text file saying the web terminal is enabled, set on the admin menu")
	fs.IntVar(&o.web3270Port, "web3270-port", 3271, "TCP port web3270 listens on, over HTTP, on the loopback address")
	fs.IntVar(&o.web3270ProxyPort, "web3270-proxy-port", 32700, "TCP port, on -host, web3270 is served on over HTTPS, through a proxy here")
	fs.IntVar(&o.web3270TN3270Port, "web3270-tn3270-port", 3272, "TCP port, on the loopback address, of the unencrypted TN3270 port web3270 is locked to")
	err := fs.Parse(args)
	return o, err
}

// files are the files backed up, and restored.
func (o options) files() backup.Files {
	return backup.Files{Users: o.usersFile, DB: o.dbPath, Tasklists: o.usersFile + ".tasks"}
}

// defaultAuditPath is where the audit log goes unless told otherwise:
// adhd-dash-audit.log in the home directory.
func defaultAuditPath() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "adhd-dash-audit.log")
	}
	return "adhd-dash-audit.log"
}
