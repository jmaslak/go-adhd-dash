# go-adhd-dash

`adhd-dash` serves a dashboard to TN3270 (mainframe) terminal clients. One
screen shows:

- the **busy light**: whether it is red, green or off, as this server
  drives the Luxafor flags attached to it (see [Busy light](#busy-light)),
  and,
  for a user with a calendar connected, their meeting under way or how long
  until their next one (or "No meetings in next 24 hours");
- the **agenda**: every meeting under way or starting in the next 24 hours,
  from the Google calendars the user has connected (see [Agenda](#agenda)),
  with the one in progress marked `NOW` and a
  countdown to the next. All-day events and out-of-office events (by
  title: "out of office" or the word "OOO") are left out. A meeting every
  other person invited to declined has a red `X` before its title. If the
  meetings do not all fit alongside the tasks, the first page gives them the room and the
  tasks move to later pages;
- the **tasks**: the cards on the Trello lists the user has linked (see
  [Tasks](#tasks)), then their recurring tasks that are due (see
  [Recurring tasks](#recurring-tasks)), then their starred checklists;
- the **weather** now, in the title row, just left of the clock: the temperature, the chance of rain or snow, and the sky,
  as `72°F 10% Partly cloudy`, at the user's weather location and in their
  units (see the preferences). It is blue, dimmer than the white title and
  clock; on a title row colored for the busy state, it is black on that
  color like the rest of the row. When the US air quality index now (as
  the weather screen's first air quality row has it: measured by the
  user's own PurpleAir sensor, else by AirNow, when either can be, else
  forecast) is above 50 (worse than Good), it follows, as `AQI 52`, in its category's color (as
  on the weather screen). It is the forecast for the hour under way,
  the first row of the weather screen's, so it costs Open-Meteo nothing
  more (see [Weather](#weather)). It is left off until the forecast is
  first read. On a screen too narrow for all of it, the sky is cut short
  first (`Partly clo>`), so that the air quality index stays whole.

The screen redraws itself every second (`-refresh`), keeping its clock
current, so it can be left up on a spare terminal; each redraw writes over
the screen without erasing it, so a command half typed survives it. A
change of the user's busy state (see [Busy light](#busy-light)) redraws it
at once.

## Usage

```
go build -o adhd-dash .
./adhd-dash
```

Then connect a TN3270 emulator (c3270, x3270, s3270, ...) to `host:port`.
Any screen size the client reports is used: Model 2's 24x80 up through
Model 5's 27x132 or larger.

The files are kept in the home directory, under names `ls` shows.
They were once dotfiles (`~/.adhd-dash-users.json` and so on): at startup,
a file left at its default name that is missing, where its old dotfile is
there, is given the dotfile, renamed, and the server logs it. With both,
the new one is used and the old one left alone.

### Trying it out with fake tasks

`./fake-trello.sh` runs the server (with `go run`) on port 3299 against a
stand-in for Trello, with made-up boards and cards, a made-up agenda, and
the busy light's hardware off, so that the task screens can be tried
without a Trello account. Every data file goes in `fake-run/` (or
`$FAKE_DIR`), which is kept between runs; nothing in the home directory is
touched. Log in as `demo`, password `dashdemo`: that user is an admin,
linked to three of the fake lists, with the other three to see with `PF9`.
Moving, completing, renaming, reordering and adding cards all work, and
last until the script stops; the cards start afresh at each run. `PORT`
and `TRELLO_ADDR` change the TN3270 port and the fake's address
(`127.0.0.1:3298`), and flags given to the script are passed on to the
server.

The stand-in is `cmd/fake-trello`, which first readies the users file
given with `-users-file` (making it if need be, and setting the Trello API
key, the user and their link afresh each time), then serves the fake API
until stopped. The server reads it in place of Trello with `-trello-url`.

### Installing on Ubuntu

`install-ubuntu.sh` installs the server as a systemd service. Run again,
it reinstalls it, to upgrade or repair it, and restarts it on the new
program; the program is replaced while the old one runs, so a failure on
the way leaves the server running, and the restart comes only once all is
in place:

```
sudo ./install-ubuntu.sh                      # builds it here, with Go 1.27.2+
sudo ./install-ubuntu.sh --binary adhd-dash   # or one built elsewhere:
                                              # GOOS=linux GOARCH=amd64 go build
```

It makes a system user, `adhd-dash`, whose home, `/var/lib/adhd-dash`,
holds the server's files; installs `/usr/local/bin/adhd-dash`, and
downloads web3270 as `/usr/local/bin/web3270` (see
[Web terminal](#web-terminal); `--no-web3270` skips it); writes the
options to `/etc/default/adhd-dash` the first time only (`--host`, `--port`
and `--http-port` set them then; by default only this machine can
connect); writes a sandboxed systemd unit, restarting the server only
after a failure (shutting it down from the admin menu stops it); and
enables and starts it. Logs go to the journal: `journalctl -u adhd-dash`.

It also writes `/etc/udev/rules.d/60-adhd-dash.rules`, giving the server's
user the Luxafor flag and the Stream Deck Mini, and first sets aside any
other rules for them, which would fight over their permissions: files of
nothing but such rules are moved to `/var/backups/adhd-dash-<date>/`, and in
files with other rules too, those rules are commented out (a copy goes to
the same place). Busy-indicator's old usbhid quirk
(`/etc/modprobe.d/luxafor.conf`), which leaves the flag no `/dev/hidraw`
node, is set aside likewise; the flag must then be plugged in again.

`move-to-prod.sh` does that on another machine: it copies this checkout
there and runs `install-ubuntu.sh`, which builds it and asks for your `sudo`
password:

```
./move-to-prod.sh                 # to busy.antelope.net
./move-to-prod.sh host [path]     # or another, its checkout at path
```

Only what is on GitHub's `main` is deployed, so that an old checkout does
not take away work already in use. It stops, with nothing copied, if there
are changes not committed, if the checkout is behind GitHub's `main` or has
commits not pushed, or if the server's copy has files this one does not,
which it lists. Those are either left from before they were removed here,
and can break the build, or work done on the server; it never deletes them.
Edits made on the server to files that are also here are overwritten. The
server's `.git`, its `build` directory and the programs built there are left
alone.

### Backups

`-backup`, or admin menu option `8`, saves the configuration and data,
the users file (users, passwords, Google and Trello links, the OAuth
clients, the site address), the database and every user's tasklists, in one
archive in `-backup-dir` (`~/backup`), named for when it was made
(`-backup` then exits):

```
adhd-dash -backup
# backed up to /home/you/backup/adhd-dash-20261002-174428.tar.gz
```

It is safe while the server runs: the database is copied as it is at one
moment. A second one in the same second is numbered (`...-174428-2`). The
archive and its directory are readable only by their owner, since the users
file holds password hashes and tokens. The audit log, and options kept
outside these files (such as `/etc/default/adhd-dash`), are not backed up.

`-restore FILE` puts them back, then exits. A file named without a
directory is looked for in `-backup-dir` if it is not in the current one.
The server must be stopped first: while it runs it holds
`<db>.lock` locked, and a restore (or a second server on the
same files) refuses to start. Everything in the archive is checked before
anything is replaced (the users file must be valid, the database sound, the
tasklists readable), and what is replaced is backed up first, to undo the
restore with. What the archive does not hold is left as it is, such as the
tasklists of a user it has none for. A backup made before the database was
renamed (holding `adhd-dash-checklists.db`) restores the same.

```
adhd-dash -restore adhd-dash-20261002-174428.tar.gz
```

Both take the same `-users-file` and `-db` as the server, so give
them any it is given. Installed with `install-ubuntu.sh`, run them as its
user, in its home:

```
sudo -u adhd-dash env HOME=/var/lib/adhd-dash adhd-dash -backup
sudo systemctl stop adhd-dash
sudo -u adhd-dash env HOME=/var/lib/adhd-dash adhd-dash -restore adhd-dash-20261002-174428.tar.gz
sudo systemctl start adhd-dash
```

### Flags

| Flag | Default | Description |
|---|---|---|
| `-host` | `localhost` | address to listen on |
| `-port` | `3270` | TCP port to listen on; TLS from the first byte while there is a TLS domain |
| `-refresh` | `1s` | how often the screens that redraw themselves (the dashboard, calendar, chat and activity viewer) do, at whole seconds |
| `-flag` | `true` | drive the Luxafor flags attached to this machine as the busy light; `-flag=false` for none (`-externalrgb` and the banner still work) |
| `-streamdeck` | `true` | use a Stream Deck Mini attached to this machine as the busy light's buttons (see [Busy light](#busy-light)); `-streamdeck=false` for none |
| `-control-port` | `0` (none) | UDP port, on `-host`, for go-busy-indicator's `busy` command to set the busy light; unauthenticated, so firewall it |
| `-externalrgb` | (none) | command run with red, green and blue arguments (0–255) at each change of the busy light's color |
| `-agenda-file` | (none) | show every user the agenda in a JSON file instead of their Google calendars |
| `-trello-url` | Trello's | the Trello API's address, for a stand-in such as `cmd/fake-trello` (see [Trying it out with fake tasks](#trying-it-out-with-fake-tasks)) |
| `-agenda-refresh` | `5m` | how often a user's calendars are read |
| `-http-port` | `3280` | TCP port the web pages (home page, privacy policy, terms of service) are served on over plain HTTP, on `-host`; `0` for none (see [Web site](#web-site)) |
| `-tls-domain-file` | `~/adhd-dash-tls-domain.txt` | plain text file the TLS domain, set on admin menu option `9`, is kept in; none, or no file, for no TLS (see [TLS](#tls)) |
| `-https-port` | `443` | TCP port, on `-host`, the web pages are served on over HTTPS while there is a TLS domain; `0` for none |
| `-acme-http-port` | `80` | TCP port, on `-host`, answering Let's Encrypt's `http-01` challenges and sending browsers to HTTPS, while there is a TLS domain; `0` for none |
| `-tls-dir` | `~/adhd-dash-certs` | where the certificates, their keys and the ACME account key are kept |
| `-tls-email` | (none) | contact email given to the certificate authority |
| `-tls-acme-url` | Let's Encrypt's | the certificate authority's ACME directory (Let's Encrypt's staging one, `https://acme-staging-v02.api.letsencrypt.org/directory`, for trying it out) |
| `-tls-import-cert`, `-tls-import-key` | (none) | import a certificate chain and its key (PEM) into `-tls-dir` for the names it is for, then exit |
| `-web3270-bin` | `web3270` | web3270's program, a path or a name looked for in `$PATH` (see [Web terminal](#web-terminal)) |
| `-web3270-file` | `~/adhd-dash-web3270.txt` | plain text file saying the web terminal is enabled, set on admin menu option `10` |
| `-web3270-proxy-port` | `32700` | TCP port, on `-host`, the web terminal is served on over HTTPS |
| `-web3270-port` | `3271` | TCP port web3270 itself listens on, over HTTP, on the loopback address |
| `-web3270-tn3270-port` | `3272` | TCP port of the unencrypted TN3270 port, on the loopback address, web3270 is locked to |
| `-db` | `~/adhd-dash.db` | SQLite database the checklists, recurring tasks and each user's timer are kept in; at its default, one at the old default, `~/adhd-dash-checklists.db`, is renamed to it at startup (see [The database](#the-database)) |
| `-checklist-json` | `~/adhd-dash-checklists.json` | JSON file checklists were kept in before there was a database, imported into `-db` at startup, then renamed with `.imported` added |
| `-users-file` | `~/adhd-dash-users.json` | JSON file the users are kept in |
| `-backup` | `false` | back up `-users-file`, `-db` and the tasklists into `-backup-dir`, then exit (see [Backups](#backups)) |
| `-restore` | (none) | restore `-users-file`, `-db` and the tasklists from a backup, backing up what it replaces first, then exit; the server must be stopped |
| `-backup-dir` | `~/backup` | where `-backup` writes, and where `-restore` looks for a file named without a directory |
| `-max-connections` | `64` | most connections open at once; `0` for no limit |
| `-max-connections-per-ip` | `16` | most open at once from one address (an IPv6 one by its /64); `0` for no limit |
| `-login-timeout` | `60s` | how long the login screen waits for a login |
| `-audit-log` | `~/adhd-dash-audit.log` | file logins, logouts and disconnections are logged to; empty for none |

The calendars are each user's own, chosen on the
`settings` screen and kept in `-users-file`; a user with none sees no
calendar information at all.

## Keys

- `PF1` / `PF2`: mark yourself busy (red) / not busy until the meetings
  under way end: the busy light, for a user who controls it, else your own
  busy state (see [Busy light](#busy-light))
- `PF4`: calculator
- `PF7` / `PF8`: previous / next page of tasks
- `PF9`: calendar
- `PF10`: every open task and recurring task, for completing or editing
- `PF11`: chat (shown on the help row only when it fits; `help` lists it)
- `Enter`: run the command typed, or with none, open the checklist the
  cursor is on in the task list, or redraw now
- `PF3`: disconnect

After the Trello tasks and the tasks on the user's tasklists, the
dashboard's task list has the recurring tasks that are due, each tagged
`[recurring]`, with when it came due (`(due 09:00)`, or `(due Fri 08:00)`
for an earlier day). One due for over an hour, past due, has its title and
when in red. Those due later today are listed too, with when they come due
(`(due 15:30)`): in blue, not counted as open, then in green, counted, from
an hour before they come due (listed then even if that is just after
midnight). One set to `Hide` until due is left off until it comes due. It
ends with the starred checklists, each as a task tagged `[checklist]` with
how many of its items are done. Both are counted in the number of tasks
open. Move the cursor onto a checklist and press `Enter` to open it. The
task screen (`PF10`) lists the tasks and every recurring task, but no
checklists.

The dashboard has a command line (`Command ===>`) above the bottom banner.
Type a command and press `Enter`; `help` lists them all, with the PF key that
does the same where there is one, and has a command line of its own. The
commands are `tasks`, `cal`, `calc`, `dbm` (the calculator in dBm mode),
`checklist`, `timer`, `weather`, `chat`, `settings`, `busy`, `green`, `off`,
`up`, `down`, `refresh`, `admin`, `help` and `exit`, in either case, with a
few aliases (`task`, `calendar`, `cl`, `wx`, `next`, `prev`, `quit`,
`logoff`, `?`).

`settings` is the user's own settings, one option per row with how each
stands, chosen by number as the admin menu's are: `1` changes their
password, `2` connects their Google calendar and chooses its calendars
(showing, e.g., "connected, 2 calendars shown"), `3` links Trello and
chooses their task lists, `4` sets their general preferences, `5` tests the
terminal, `6` sets their own PurpleAir sensor (showing "sensor 12345"),
`7` sets up their tasklists, and `8` makes an API key (see [API](#api)).
Each of those comes back to the settings screen, saying what was
done.

The PurpleAir screen takes a PurpleAir API key (a read key, from
<https://develop.purpleair.com/>), the sensor's index (the number in its
link on PurpleAir's map, `select=12345`), and, for a private sensor, its
own read key. While one is set, its air quality is the air quality now on
the weather screen and the dashboard, in place of AirNow's or the
forecast (see [Weather](#weather)). `Enter` reads the sensor to check
them before saving: a key PurpleAir refuses, a sensor it does not have
(or a private one without its read key), or a read key not the sensor's,
is refused and nothing is saved; one it reads is saved, the screen saying
its name and air quality now (`Saved: Back yard, now 44 Good.`). One that
cannot be checked, PurpleAir being out of reach, or whose reading will
not do (every channel downgraded, or no humidity), is saved anyway, the
screen saying so. Blanking every field removes it; `PF3` goes back,
asking first if a change is typed. They are kept with the user in
`-users-file`, as `"purpleair": {"api_key": "...", "sensor": 12345,
"read_key": "..."}`; neither key is logged.

The terminal test shows what the terminal reported of itself on
connecting (its type, size, code page and LU name); every color (and the
terminal's default) in each kind of highlighting, `Normal`, `Intense`,
`Reverse`, `Underscore` and `Blink`, to see which it shows; and every
EBCDIC character, X'40' to X'FE', as its code page has them, sixteen to a
group after their first hex digit (`4x` to `Fx`), under their second. X'FF'
cannot be sent (it is the telnet IAC), and a code point the code page has
nothing printable for (as 037's soft hyphen, X'CA') is blank. Type in the
`Type here` field and press any key: the screen shows what the server
received (quoted, so that spaces and odd characters show), the key, and
where the cursor was. `PA1`-`PA3` and `Clear` send neither what was typed
nor the cursor, and the screen says so. `PF3` goes back.

The tasklists screen is for the user's own lists of one-time tasks, kept by
the server rather than in Trello. Each user starts with one, `Inbox`. They
are listed in alphabetical order; one added or renamed takes its place when
saved. The order they are in on other screens is not changed. Type a name on
a blank row to add a tasklist, or over a name to rename it, its tasks
staying on it. Clear a name to remove a tasklist; its tasks must be moved or
completed first, and one tasklist must be left. Each has an `X`, which shows
its tasks on the task screen and the dashboard, and a tag, up to 10
characters (no spaces, commas or brackets), for its tasks to be shown with,
as `[tag] title`; a tasklist with none shows its tasks' titles alone. One
without the `X` can still be seen with `PF9` on the task screen, and have
tasks added from there or moved to it. A `T` makes the list temporary: tasks
moved to it go back at midnight to the lists they came from. Names are green
when shown, turquoise when not, and blank rows are red. `PF7` and `PF8`
page, `Enter` saves every page, and `PF3` goes back; with edits not saved it
warns first, and `PF3` again goes back without saving.

On the main preferences screen, `Avoid flashing` is `Y` or `N`
(blank is `N`). With `Y`, nothing flashes: the timer shows `DONE`
steadily, in red, rather than flashing the screen, and the dashboard's
line about a timer whose time is up is steadily red. `Weather location`
is where the weather screen's forecast is for: a city or town, then,
after commas, optionally its state, province or region (by name, or a US
state's two-letter abbreviation) and its country (by name or code), as
`Denver, CO, USA`, `Portland, ME` or `Paris, France`; it is
`Denver, CO, USA` until the user types another, and blank is that again.
A new one is looked up with Open-Meteo when `Enter` is pressed (see
[Weather](#weather)): of the places matching, the most likely is kept,
and the message on going back names it, as "Your preferences are saved;
the weather is for Portland, Maine, United States." One that matches no
place, or cannot be looked up, is refused, and nothing is saved.
`Weather units` are the weather screen's: `F` for degrees Fahrenheit and
miles per hour, `C` for degrees Celsius and kilometers per hour, in either
case; blank is the usual ones where the weather location is (`F` in the
United States, `C` anywhere else). Anything else is refused. `Time zone` is an
IANA zone name, such as `America/Denver`, `Europe/Amsterdam` or `UTC`;
blank is the server's. Every time the user is shown is in it: the clock
in each screen's title, the agenda and calendar (an all-day event keeps
its date), the timer's end, recurring tasks' due times (a task due at
09:00 is due at 09:00 in the user's zone), Trello due dates and comments,
chat messages, and the activity viewer. A zone that does not exist is
refused. `PF1` with the cursor on the time zone lists every zone, in
columns, opening at the page of the one typed, which is picked out; `PF7`
and `PF8` page, and `PF3` goes back to the preferences as they were typed.
The list is `internal/session/zonenames.txt`, made from the zone data of
the Go that builds the server (which `time/tzdata` embeds) by `go generate
./internal/session`; run that after a Go upgrade. `Calendar clocks` are
the times listed under the calendar's month, up to 10, each a time zone
(`PF1` on one lists them, as for the time zone) and, optionally, the name
it is shown by there, up to 14 characters; without one, it is the zone's
city (`Buenos Aires` for `America/Argentina/Buenos_Aires`). Until the user
changes them, they are the usual six (Denver, Los Angeles, New York,
Japan, Amsterdam and UTC), filled in on the screen. Blank rows are
dropped and the rest kept in order; with every row blank, the calendar
shows none. A name without a zone, or a zone that does not exist, is
refused. `Enter` saves them (the settings screen then shows "no flashing"
and the zone beside option `4`); `PF3` goes back without saving. They
are kept with the user in `-users-file`, as `"preferences": {"no_flash":
true, "time_zone": "America/Denver", "clocks": [{"zone": "Asia/Tokyo",
"name": "Japan"}], "location": {"typed": "Portland, ME", "name":
"Portland, Maine, United States", "latitude": 43.65737, "longitude":
-70.2589, "country": "US"}, "units": "C"}` (no `clocks` for the usual
ones, `[]` for none; no `location` for Denver; no `units` for the usual
ones there), and
take effect at once, in every session of theirs. The login screen, before anyone is logged in, shows
the server's time. The commands `google` (or `gcal`), `trello` and `password`
(or `passwd`) still open them straight from the dashboard, and come back
there, but `help` does not list them. The dashboard's timed redraw writes over the screen
without erasing it, so a command half typed survives it.

The chat (`chat` or `PF11`) is shared by every session of this server, each
posting as its user's name. Names are shown as wide as the longest posted, up to 16 characters,
and cut beyond that. Type a message on the `Message ===>` line and press
`Enter` to send it; the newest messages are at the bottom, above that line,
with your own names in white. Every other session on the chat screen shows
a message the moment it is sent, redrawing over the screen without erasing
it, so a message half typed there survives. The heading lists who is on the
chat screen. `PF7` / `PF8` scroll a page older / newer (a message arriving
meanwhile does not move what is shown), and sending goes back to the
newest. `PF3` goes back to the dashboard. Messages are kept in memory only,
the newest 1000, and are lost when the server stops.

The admin menu (`admin`) lists its options by number; type one on the
`Option ===>` line and press `Enter`, or `PF3` to go back.

- `1`: shut down the server, after a confirmation (`PF4`) saying how many
  other sessions it disconnects. Every session is shown a goodbye screen and
  disconnected, a session in the middle of saving a checklist or completing
  tasks finishes first, and the server exits (status 0). Sessions that have
  not disconnected within 5 seconds have their connections closed, but the
  server still waits for them to finish anything they are writing. Any
  session can do this; the server listens on `localhost` unless `-host` says
  otherwise.
- `2`: the activity viewer: every session connected to this server, in
  the order they connected, with its LU name (one the server gave it, in
  the same `AD` form, if its client does not speak TN3270E and so
  negotiated none; blank only while it is still connecting), the screen it is on (a
  checklist by name), who it logged in as, when it connected, how long
  since a key was last pressed, and its IP address; this session is marked `*`. Type `X` in the
  `S` column beside sessions and press `PF6` to terminate them: a
  confirmation lists them (and says so if this session is among them), and
  `PF4` there terminates them, `PF3` goes back with the marks kept. Each
  terminated session is shown a goodbye screen and disconnected, finishing
  anything it is in the middle of first; one not gone within 5 seconds has
  its connection closed. Until it is gone its screen shows as
  `Terminating`. `PF7` / `PF8` page, `Enter` refreshes (keeping the marks),
  and `PF3` goes back to the menu. It also redraws every `-refresh`, like
  the dashboard, writing over the screen
  without erasing what is typed. Until a key is pressed, each session stays
  in its row, so that a mark stays beside the session it was typed for: one
  that has disconnected shows as `Disconnected`, and new ones are added at
  the end.
- `3`: clear the chat, after a confirmation (`PF4`) saying how many
  messages it deletes. Every session on the chat screen shows it emptied at
  once.
- `4`: the users (see [Users](#users)).
- `5`: the Google OAuth client every user connects their calendar through
  (see [Agenda](#agenda)).
- `6`: the web site: its public address, and the organization and contact
  email its privacy policy and terms name (see [Web site](#web-site)).
- `7`: the Trello API key every user links their Trello account through
  (see [Tasks](#tasks)).
- `8`: back up the users, database and tasklists, at once, as `-backup`
  does; the menu says the archive's name and directory, or why it failed (see
  [Backups](#backups)).
- `9`: TLS: the domain name the server is reached at, which turns on TLS
  for terminals and HTTPS for the web pages, or blanked, turns them off,
  each after a confirmation (`PF4`); see [TLS](#tls).
- `10`: the web terminal: enable or disable web3270 (`Y` / `N`); see
  [Web terminal](#web-terminal).
- `11`: the AirNow API key the air quality is measured through (see
  [Weather](#weather)).

### Users

Any user changes their own password on the `settings` screen (option `1`,
or `password` on the dashboard): their current password, then the new one twice, all typed
hidden, and `Enter`. It is refused if the current one is wrong, the two
new ones differ, or it is the same as the old one; `admin` cannot go back
to the default password `admin`.

A user name has at most 8 characters, only ASCII letters, digits, `.`,
`-` and `_`, not starting with `.` or `-`, and is unique, ignoring case
(logging in ignores case too); the login screen's and the user editor's
name fields hold no more.
The rule holds for the whole users file: one with a name breaking it
(written by hand, or by an older version) refuses every change until that
name is fixed in the file, and says which. Such a user can still log in.

A password, set here or by an admin (adding a user, or `P` in the user
editor), must have at least 8 characters, and must not contain the user
name, in any case. Passwords set before this rule keep working. Three wrong current passwords go back to
the dashboard. Sessions already logged in, here and on the web site, stay
so. An admin changes anyone's with `P` in the user editor, below.

The users are kept in `-users-file`, which is made when the server starts
if it does not exist, holding one user, `admin`, with the password `admin`.
Logged in with it, at the login screen like anyone, the admin gets the
CHANGE PASSWORD screen and nothing else until it is changed (`PF3` there,
or three wrong current passwords, log off), and the log says so. The web
site refuses it. The file is readable only by its owner and
rewritten by atomic rename; passwords are stored hashed with Argon2id (RFC
9106's second recommended parameters: 64 MiB, 3 passes, 4 lanes, a 16-byte
random salt), in PHC string format, so the parameters can be raised later
without breaking the hashes already stored.

Admin menu option `4` lists the users, a page at a time (`PF7` / `PF8`),
each with a one-character command field, a `Type` field, and a `Flag`
field:

- type `D` beside a user to delete them (a confirmation lists them first,
  and saves nothing until `PF4`; `PF3` goes back with what was typed left
  as it was). A deleted user's checklists and Google calendar go with
  them: the checklists are deleted (the confirmation says how many), the
  calendar was kept in their entry, and Google is asked to withdraw its
  authorization. Their ID is never given to another user, and any
  checklists of a user no longer there are deleted when the server starts. Or type `P` to change their password:
  the bottom rows then ask for it (typed hidden), `Enter` saves it and
  `PF3` cancels;
- type over a user's `Type` (in any case) to change what kind of user they
  are: `user`, an ordinary user; `admin`, who can open the admin menu;
  `restricted`, who can use the calculator and nothing else (see below); or
  `newuser`, an account for signing up users of their own (see below),
  which cannot control the busy light. In the users
  file, `admin` and `restricted` are the `admin` and `restricted` flags,
  and `newuser` the `new_user` flag; at most one is set, and none for
  `user`;
- type `Y` or `N` under `Flag` for a user to control the busy light or
  not: their calendar's meetings light it, and they can set it by hand
  (see [Busy light](#busy-light)). A restricted user cannot;
- on the bottom rows, type a new user's name, their `Type` (blank is
  `user`), and their password, to add them. There is no room there for
  `Flag`: add the user, then type `Y` on their row.

`Enter` (or paging) saves everything typed at once. Names must be unique
(ignoring case) and made only of the characters allowed, at least
one user must stay an admin: a change that would break any of these is refused whole, with what was
typed left to fix (passwords aside, which are never drawn again). `PF3`
goes back to the admin menu without saving.

### Login

Every session logs in first, on a `LOGIN` screen under an `exec/3270`
banner, with a user name (ignoring case) and password from the users.
`admin` with the default password `admin` logs in only to change it (see
[Users](#users)). Three wrong tries,
or a minute without logging in (`-login-timeout`), disconnect it; `PF3` disconnects at once. Each login,
and each failed one, is logged with the address it came from.

Every session goes by an LU name of the server's own, `AD` and a number,
whatever name its client asks for; one without TN3270E, which asks for
none, is given one all the same.

A user who is not an admin cannot open the admin menu.

### Audit log

`-audit-log` gets a line for every login, failed login, logout and
disconnection, appended and flushed to disk as it happens (the file is made
readable only by its owner). Each line is the time, the event, and
`key=value` fields, a value quoted when it is empty or holds a space:

```
2026-09-29T20:53:56-06:00 LOGIN-FAILED user=bob lu=AD000002 ip=127.0.0.1 session=2 try=1
2026-09-29T20:53:56-06:00 LOGIN user=bob lu=AD000002 ip=127.0.0.1 session=2
2026-09-29T20:53:56-06:00 LOGOUT user=bob lu=AD000002 ip=127.0.0.1 session=2
2026-09-29T20:53:57-06:00 DISCONNECT user=bob lu=AD000003 ip=127.0.0.1 session=3 reason="connection lost: EOF"
2026-09-29T20:54:10-06:00 USER-CREATED user=amy lu=AD000004 ip=127.0.0.1 session=4 by=signup
```

`LOGIN-FAILED` names the user as typed, with `try` counting the tries. A
session that logged in ends with `LOGOUT` when the user leaves (`PF3` or
`exit` on the dashboard, `PF3` in a restricted user's calculator, or `PF3`
or signing up on the sign-up screen), or
else `DISCONNECT` with a `reason`: `connection lost` (and why), `terminated
by an administrator`, or `server shut down`.
Connections that never log in are not logged there, only in the server's
own log. `USER-CREATED` records a user signing up on the sign-up screen:
`user` is the user made, `by` the new-user account they signed in as.

A restricted user goes straight to the calculator on logging in, and has
nothing else: `PF9` switches between it and the dBm calculator, and `PF3`
(shown as `PF3=Log off`) logs them off. A change to a user's restricted
flag takes effect at their next login.

A user of type `newuser` is an account for letting people sign
themselves up: give out its name and password, and whoever logs in as it
gets the SIGN UP screen and nothing else. There they type a user name of
their own (by the same rules as any) and a password twice (at least 8
characters, not containing the name), and press `Enter`: an ordinary
user is made (type `user`, not controlling the busy
light), recorded in the audit log, and the session ends, saying to
connect again and log in as the new user. `PF3` logs off. One user is
made per connection; a name taken, or a password that will not do, is
said so, and the passwords must be typed again. A new-user account cannot
sign in on the web site. If an admin changes its type while someone is on
the sign-up screen, it makes no user, and the session ends.

The activity viewer shows who each session logged in as; so does the
chat. Someone on the chat screen in two sessions is
listed there once.

On the calendar, a month is shown with the selected day's events beside it. Move the cursor onto a day and press
`Enter` to select it.

- `PF7` / `PF8`: previous / next month
- `PF4`: back to today
- `PF3`: back to the dashboard

The calendar reads each month from Google as it is shown and reuses it for
`-agenda-refresh`, separately from the today-and-tomorrow agenda. A user
with no calendar connected sees the month and the clocks, with a note to
connect one in `settings`. The clocks, under the month, are the user's
choice, set in their preferences.

The task screen lists every open task, whatever its tags. Type `X` in the
`S` column beside tasks, then press `PF5` to move them or `PF6` to complete
them; a confirmation lists them, and `PF4` does it. Marks are kept while
paging. Typing `X` moves the cursor on to the next task's mark. Titles are
only to look at here; `PF1` renames a task.

The `Filter:` field at the top narrows the list: type some text there and
press `Enter` (or a PF key), and only the tasks with that text in their tags
or title are shown, whatever its case, with the heading saying how many
match. Paging goes over the matching tasks alone, and a changed filter goes
back to the first page. Clear the field to show every task again. The
filter stays while you move, complete, rename or add tasks, and on a list
shown with `PF9`, which has a filter of its own. Marks on tasks the filter
hides are kept and still count: `PF5` and `PF6` act on every task marked,
and the confirmation lists them all.

- `PF1`: the task's details, to rename it: its notes, checklists and more
  (below); on a recurring task, its screen, to edit it; on a task on a
  tasklist, its title and due date, to change them
- `PF2`: add a recurring task (see [Recurring tasks](#recurring-tasks))
- `PF4`: add a task to a tasklist or Trello list
- `PF5`: move the marked tasks to another tasklist or Trello list, after
  confirmation
- `PF6`: complete the marked tasks, after confirmation
- `PF7` / `PF8`: previous / next page
- `PF9`: show any tasklist or Trello list, including those not on
  the task list, on a task screen of their own
- `PF10` / `PF11`: move the task marked (or, with none marked, the one the
  cursor is on) up / down one place in its tasklist or Trello list
- `Enter`: keep the marks typed, and apply the filter typed
- `PF4` (on a confirmation): complete
- `PF3`: back (from a confirmation, to the list with the marks kept)

`PF1` shows the details of the task marked, or with none marked, the one the
cursor is on, read from its Trello card: its full title and its due date
(marked overdue, or complete), to type over, then, only to look at, its
list, its labels, its notes (Trello's description, which `PF4` edits), each
of its checklists with how many items are done and each item checked `[X]`
or not `[ ]`, and its newest twenty comments, long text wrapped, a page at a
time (`PF7` / `PF8`). `PF3` goes back with the marks kept. It works on a
list shown with `PF9` too. (The task screen's help row leaves out `PF5` and
`PF6`, for room: the row above it says what they do.)

To rename a task, type over its title on its details screen (the first
page; the field takes up to four rows, as the title needs) and press
`Enter`: the task is renamed at once, and `PF3` then goes back to the task
screen, which shows the new title. Only `Enter` saves; other keys keep what
was typed, paging too. `PF3` with a
title typed and not saved warns first: `Enter` saves it, or `PF3` again
goes back without saving. If it cannot be renamed, the screen says why and
keeps what was typed. A title cannot be blanked (to finish a task,
complete it). A title too long for the field is shown cut short; typing
over it renames the task to what is typed.

`PF4` on the `PF1` screen of a Trello card or a task on a tasklist shows its
notes, to read and edit, a page at a time (`PF7` / `PF8`). Type over them
and press `PF4`, which asks before saving: `PF4` again saves every page and
goes back to the task, and `PF3` returns to editing. `PF3` leaves without
saving; if anything was changed it asks first, and there `PF4` discards the
changes and `PF3` returns to editing. `Enter` does not save: it moves the
cursor to the next row. Recurring tasks have no notes.

A line of notes longer than the screen goes on in the next row, which a mark
at the right shows: `+`, or `-` where it was cut within a word, such as a
long web address. The marks are not part of the notes. Typing past the end
of a row into a blank one goes on with the same line. On the cursor's row,
`PF9` inserts a blank row above, `PF5` deletes it, and `PF6` changes its
mark, in turn: `+` or `-` to join the next row to its line, or none to end
the line there. A character the terminal cannot show is a `?`, and is kept
as it was unless it is typed over.

Notes can be up to 16,384 characters. If they were changed somewhere else,
at Trello for example, after they were opened, saving asks again
rather than lose that change: `PF4` replaces them, and `PF3` returns to
editing.

A Trello card or a task on a tasklist can have a due date, typed as
`yyyy-mm-dd` when adding it (`PF4`) or on its `PF1` screen; blank is none.
It is due by the end of that day, in the user's time zone. The task screen
shows it as a tag (`[due today]`, `[due Wed]`, `[due Jan 20]`) and the
dashboard after the title, both in red, with the title, once it is overdue.
It does not change the order of the tasks, set the busy light or add a
calendar event. At Trello, a card's due date has a time too: one set here
is 23:59, unless the card has a time already, which is kept and shown
(`[due Wed 17:00]`). A card given a new due date is no longer marked
complete, and one marked complete shows its due date only in its details.

A list can be temporary, for example one of tasks to do today: type `T` in
its `T` column where tasklists (`settings` option `7`) or Trello lists are
chosen. At midnight in the user's time zone, the server moves each task
moved to it back to the bottom of the list it came from. Until then the task
screen tags it `[back to Errands]`, and its `PF1` screen says where it goes,
`PF6` there having it stay. Moved on to another temporary list, it still
goes back to the first list. It stays if it is completed or moved to any
other list first, at Trello as well, or if the Trello list it came from has
been closed. A task added to a temporary list, or already on it when it was
made temporary, stays there. Tasks waiting to go back still do if the list
stops being temporary. If the server is not running at midnight, they go
back when it next starts; if Trello cannot be reached, it tries again every
fifteen minutes. This works across Trello and the tasklists too: a card
moved to a temporary tasklist goes back to its Trello list, and a task moved
from a tasklist to a temporary Trello list goes back to that tasklist, or
stays if the tasklist has been removed or renamed. A tasklist cannot be
removed while a task is to go back to it from another tasklist.

Cards moved to a temporary list at Trello, by anyone, go back too. To find
them, the server reads which list every open card on your open boards is on,
every five minutes and just after midnight, while you have a temporary
Trello list. The tag shows once that has found the card and the task screen
has read its tasks again, which can be fifteen minutes. A card goes back to
the list it was last seen on. One added at Trello and moved to a temporary
list within those minutes was never seen elsewhere, so it stays.

`PF10` and `PF11` move one task within its own tasklist or Trello list, past
the task before or after it there: on the task screen, which lists several
lists' tasks in turn, tasks of other lists in between are passed over. The
cursor follows the task. It cannot go above the first of its list or below
the last; to move it to another list, use `PF5`.

`PF4` adds a task: type its title, a due date if it has one, and the number
of the tasklist or Trello list to put it on, from those whose tasks the task
screen shows (with only one, it is picked already), then press `Enter`.
Tasklists are set up on the `settings` screen, option `7`. To add to any
other list, show it with `PF9` and press `PF4` there.

`PF1` on a task on a tasklist changes its title and due date, and shows its
notes, which `PF4` edits. Completing it deletes it.

`PF5` moves tasks to any tasklist or Trello list, from either, and tasks of
both kinds can be marked together. A task takes its title, due date and
notes with it. A card moved to a tasklist is archived at Trello, not marked
complete, and the task remembers it: moved to Trello again, it is that card
again, with its checklists, comments and labels, and the title, due date and
notes the task has now. Its checklists, comments and labels cannot be seen
while it is on the tasklist. A due date's time of day is not kept there
either, but the card has it still, if the day is not changed. A task made on
a tasklist becomes a new card. If a move across fails part way, the task can
be on both, never on neither, and the screen says so.

`PF9` shows a tasklist as it does a Trello list, and `PF4` there adds to it.

The server adds `.tasks` to the users file's path for the directory,
by default `~/adhd-dash-users.json.tasks/`. Each user's file is named
after their numeric user ID, for example `3.json`. Backups include them
(see [Backups](#backups)). A deleted user's tasklists, and the tasks on
them, are deleted with them; any of a user no longer there are deleted when
the server starts.

When you pick a Trello list, a card is added at the bottom of that list, and
the task screen comes back saying it was added; marks typed
before `PF4` are kept. If the card cannot be added, the screen says why.
`PF3` goes back without adding.

`PF5` lists the tasklists and every open list on every Trello board you can
see, not only those your tasks come from (those show their tag), a page at a
time (`PF7` / `PF8`). Lists with a tag come first, then the rest, each
sorted by the name shown, board first. Type any character beside one and
press `Enter`; a confirmation lists the tasks and the list, and `PF4` moves
them to the bottom of it, which may be on another board, then goes back to
the task screen saying how many moved. A task moved to one of your lists
stays on the task screen, with that list's tag; moved anywhere else, it
leaves. `PF3` on the confirmation picks another list; on the lists, it goes
back with nothing moved. Moving stops at the first task that fails; it stays
marked, to try again.

`PF9` lists the tasklists and every open list on every Trello board you can
see, in the same order as `PF5` (those your tasks come from show their tag),
a page at a time. Type any character beside one and press `Enter` to show
its open cards on a task screen of their own (TRELLO LIST, or TASKLIST); the
heading says whether they are on your task list. It works as the task screen
does: mark, move, complete, rename (from `PF1`), reorder and add (`PF4` adds
to the bottom of that list), with the same keys. Its cards are read again
after every change, and once a minute. `PF3` goes back to the lists, and
`PF3` there to the task screen as it was left, with any marks kept; `PF9`
also goes back to the lists. If Trello cannot be read, the tasklists are
still listed, with why in red above them.

The task screen never redraws on a timer, since that would wipe marks typed
but not yet sent.

Completing a task marks its Trello card's due date complete and archives the
card in Trello. If Trello fails, the task is left open. Tasks are marked by
card, so tasks added or completed elsewhere since the screen was shown do not
matter. Completing stops at the first task that fails; it stays marked, to
try again.

### Recurring tasks

A recurring task is kept in `-db`, not Trello, and comes due at a time of
day, in the user's time zone, on the days its schedule says. It shows on the
dashboard's task list from then until it is completed on the task screen,
which marks it done at that moment and gives it the next day it comes due.
A user without Trello linked has the task screen for their tasklists and
recurring tasks alone.

The task screen lists all of a user's recurring tasks after their Trello
tasks, in the order they come due, each tagged
`[recurring]` and with when it came due (`[due 09:00]`) or, if not yet due,
when it next does (`[next Tue 09:00]`), colored as on the dashboard: red
(tags too) once due over an hour, green while due or due within the hour,
blue while due later. Those not yet due are not counted as open. They are marked and completed (`PF6`) as Trello tasks are, and
renamed on their own screen (`PF1`). They cannot be moved (`PF5`) or reordered
(`PF10` / `PF11`). Completing one not yet due marks that coming one done.
Each task is marked by the day it is due as shown, so completing it again from
a screen drawn before it was done, in this session or another, does
nothing and says so.

`PF2` on the task screen adds one. `PF1` on one edits it. Either way, the
recurring task screen asks:

- `Title`;
- `Time`: when it comes due, 24-hour, `hh:mm` (or `hhmm`);
- `Starts`: the first day it may come due, `yyyy-mm-dd`; today, filled in
  already, or later. A task starting today at a time already past is due at
  once. An edited task may keep the start it had, though that is now past;
- then either the days of the week, each marked `X`, and `Every` so many
  weeks (1 to 52; `1` is every week), counted from the week of the first
  marked day from the start. Weeks start on Monday;
- or `Days apart` (1 to 999), and `After done`: `N` for a fixed schedule,
  every so many days from the start however late it is done; `Y` for that
  many days after it was last done, at the time of day it was done (to
  the minute): done at 18:05, it comes due again at 18:05. Its `Time` is
  only when it first comes due; once it is done, the edit screen shows the
  time it was done;
- `Hide`: `Y` keeps it off the dashboard until it comes due, rather than
  listing it while due later today or within the hour; `N`, the default,
  lists it then. The task screen lists it either way.

`Enter` saves it and goes back to the task screen, saying when it is next
due. Changing its title alone keeps when it is due. Changing its schedule,
time or start makes it due on the first day of the new schedule from today
on. `PF6` deletes it, once confirmed with `PF4`; any other key keeps it. `PF3` goes back without
saving.

Done late on a fixed schedule, occurrences missed are skipped: a task due
every Monday and Wednesday, done on Thursday, comes due next Monday. Done
before it is due, it comes due on the occurrence after the one it was due on.

The timer (`timer`) asks how long, as `hh:mm` (hours and minutes: `1:30`
is an hour and a half, `0:05` five minutes) or as hours, minutes and
seconds, each optional but in that order (`2h3m20s`, `45m`, `90s`), in
any case, up to 99:59:59; or, on its second line (`Or until`), until when,
as an alarm: a 24-hour time, `hh:mm` or `hh:mm:ss` (or `hhmm`), the next
time it comes, today or, if already past, tomorrow, in the user's time
zone (the clock in the title row). Type one or the other, not both. On its third
line (`What for`), type what the timer is for (up to 40 characters, such
as `laundry`), shown as it runs and once done; left blank, it is `Timer`.
`Enter` starts it. Counting down to a time of day, it shows `Until` that time
(and `tomorrow` if so) below the digits. It then counts down in
large digits filling the screen, redrawn each second (`mm:ss`, or
`h:mm:ss` for an hour or more), green, then yellow in the last minute and
red in the last ten seconds, with when it ends below (the time of day;
`tomorrow` after it on the next day, or the day of the week first later,
as `Ends Thu at 01:00:00`); `PF3` goes back to
the dashboard, leaving it running (`timer` shows it again), and `PF6`
stops it.
When it is done, the screen flashes `DONE`, filled with red every other
second (or, for a user who avoids flashing, shows it steadily), until
`Enter` (or `PF6`) dismisses it and goes back to the dashboard; `PF3` goes
back leaving it done, to show again the next time the timer is opened. The
terminal does not beep (go3270 cannot sound the alarm).

Each user has one timer, kept in `-db` beside their checklists,
so it survives leaving its screen and restarting the server, and is shared
by all their sessions: started in one, it counts down in every one showing
the timer screen (which, asking, checks each second, keeping what is
typed); stopped or dismissed in one, the others go back to asking, saying
so. Starting a timer replaces any running. One that ran out unseen, or left
done with `PF3`, shows `DONE` the next time the timer is opened. A
deleted user's timer goes with them.

While a user has a timer, the dashboard shows it above the agenda, with a
blank row above and below (with no timer, those rows go to the agenda and
tasks), counting down as the dashboard redraws, in the timer's colors:
`Timer: Laundry, 04:59 left, ends 09:05:00` (with no note, just
`Timer: 04:59 left, ...`; `tomorrow` after the time on the next day, or
the day of the week before it later, as `ends Thu 01:00:00`), then,
in red, `Timer: Laundry, time is up. Type TIMER to dismiss it.`, the
whole row flashing in reverse video every other second (steadily red, not
flashing, for a user who avoids flashing). While it shows, the dashboard
is redrawn as the timer runs out and each second while it flashes, even
with a slower `-refresh`. The note
is cut to the room the rest of the line leaves, so the line never runs
past the screen's edge and the rest is always whole. It goes
once the timer is stopped (`PF6`) or dismissed on the timer screen.

The weather screen (`weather`, or `wx`) is the forecast for the next 24
hours at the user's weather location (see the preferences), one row an
hour, in two columns of twelve so that it fits on a 24 by 80 screen: the
first from the hour under way, the second the twelve after. Each row has
the hour, as the day and time in the user's time zone (`Sun 15:00`), the
temperature, the chance of rain or snow (`Prec`), the wind speed, and
what the sky is doing (`Partly cloudy`, `Light snow`, `T-storm, hail`).
It is in the user's weather units (see the preferences), or without
them, in degrees Fahrenheit and miles per hour for a place in the United
States and degrees Celsius and kilometers per hour anywhere else, as the
column headings say. The heading names the place as found, and when the forecast
was read (`(as of 09:55)`), or that it is being read. Under it are two
rows of the air quality, as the US air quality index with the EPA's
category. The first is now, and where it is from: measured by the user's
own PurpleAir sensor, if they have set one (on the settings screen) and
it has reported within the hour, as `Air quality now: 72 Moderate,
measured 09:55 by your PurpleAir, Back yard` (when PurpleAir last heard
from it, `indoors` for a sensor registered as inside, then its name);
else by AirNow's monitors, as `Air quality now: 61 Moderate, measured
09:00 by AirNow, Denver` (the start of the hour observed, then AirNow's
reporting area),
or, with no AirNow API key set, outside the United States, Puerto Rico,
Canada and Mexico, with no monitor reporting near enough, or with the last
measurement three hours old or more, forecast for the hour under way, as
`Air quality now: 39 Good, forecast by Open-Meteo`. The second is the
worst forecast of the 24 hours, with when, as `Worst forecast, next 24
hours: 112 Unhealthy (sens.), Sun 17:00`. Each index is
in its category's color: green for Good (0 to 50), yellow for Moderate
(to 100), red for Unhealthy for sensitive groups, `Unhealthy (sens.)`
(to 150; the EPA's orange, which the 3270 lacks), intensified red for
Unhealthy (to 200), pink for Very unhealthy (to 300), and intensified
pink for Hazardous. The forecast index is from Copernicus's atmosphere
model, on a grid some kilometers wide, not measured, so it can differ
from AirNow's, most of all in wildfire smoke. If either cannot be read,
the message row says so, in red, and the index read before is still
shown; if AirNow refuses its key, it says an admin can change it. So too
for the user's PurpleAir sensor: if it cannot be read, its key is
refused (saying to change it in `settings`), or it has not reported
within the hour (saying since when), the message row says so, and the air
quality now is AirNow's or the forecast's. If the forecast cannot be
read, the message row says why, in red, and any forecast read before is
still shown; the dashboard's title row goes on showing the hour under way
from it, without saying it is old. The screen redraws itself as the dashboard does, `Enter`
redraws it now, and `PF3` goes back to the dashboard.

The calculator is RPN. Type numbers and the operators `+ - * / ^`,
separated by spaces, and press `Enter`: numbers are pushed and operators
applied in order, so `0x1F 3 ^` pushes 31 and cubes it. Numbers are decimal
(`42`, `-1.5`, `1e3`) or hex integers (`0x1F`, `-0x10`). Each stack level is
shown in decimal and, for an integer, hex. The decimal column puts commas
between groups of three digits (`1,234,567.89`); numbers are still typed
without them. Integers are exact at any size, and `/` gives an integer when
it divides evenly; anything else is a float, with no hex. A line with an
error changes nothing and is left to fix. The stack lasts as long as the
connection.

- `PF4` / `PF5` / `PF6`: drop the top number / swap the top two / clear,
  after running whatever is typed
- `PF9`: switch between plain numbers and dBm
- `PF3`: back to the dashboard

In dBm mode every value carries a unit, written straight after the number:
`dBm` or `mW` for a power, `dB` for a gain or loss (the `B` and `W` may be
either case: `10dbm`, `5mw`). A power is shown in both dBm and mW, a gain in
dB and as the ratio it multiplies by. A number with no unit is a plain
number, for scaling. The operators work by what the values are:

| | power, power | power, dB | dB, dB | with a plain number |
| --- | --- | --- | --- | --- |
| `+` | sum of the powers (mW) | gain: dBm + dB | dB + dB | - |
| `-` | difference of the powers (mW) | loss: dBm - dB | dB - dB | - |
| `*` | - | - | - | scales a power (mW) or a gain (dB) |
| `/` | ratio, in dB | - | - | scales a power (mW) or a gain (dB) down |
| `^` | - | - | - | raises a power (mW) to the number |

So `0dBm 0dBm +` is 3.01 dBm (1 mW + 1 mW), `10dBm 3dB +` is 13 dBm, and
`10mW 2 *` is 20 mW. `dB + dBm` is a gain too; anything else not in the table
is refused. Each mode has its own stack.

`sum`, `avg` (or `mean`), `median` and `stdev` replace the whole stack with
the total, the mean, the median or the standard deviation of everything on
it: `1 2 3 4 avg` leaves 2.5, and `1 2 3 4 median` leaves 2.5 too, the mean
of the middle two. `stdev` is the sample standard deviation (dividing by one
less than the count), so it needs at least two numbers, and is always a
float. In dBm mode the values must all be of one kind: powers add in mW, so
`avg` of powers is the average power (`1mW 3mW avg` is 2 mW, 3.01 dBm), and
the median of an even count averages the middle two in mW; dB values add in
dB. `stdev` of powers is the spread of their dBm readings, in dB
(`0dBm 2dBm stdev` is 1.41 dB); of dB values, in dB.

The checklists (`checklist` or `cl`) are named lists of items, each
checked off with an `X`, kept for reuse. Each user has their own: no one
sees, changes or moves another's, and the dashboard lists only the user's
own starred ones. Checklists from before they were each a user's are given
to the admin user (the admin called `admin`, else the first admin) when the server starts, which it logs. `PF6` unchecks every item, after
confirmation, to start the list over. The first screen lists the
checklists, with how many of each one's items are done: green when they
all are, red when some are not.

On the list, each checklist's row has an `S` column, to select it, a `*`
column, to star it, then its name. On a checklist, each item's row has an
`X` column, to check it off, then the item. Names and items can be typed
over.

- on the list, type a name on the blank row after the last checklist and
  press `Enter` to add it; the row has a `*` column too: type in it to add
  the checklist starred (it does nothing without a name beside it). A full
  last page is followed by a page with just the blank row;
- on a checklist, type items on the blank rows that fill out the last page
  after the last one, and press `Enter` to add them, in order (rows left
  blank are skipped); the cursor goes to the first blank row after them,
  to add more. A full last page is followed by a page of blank rows;
- on the list, type `S` (or any character) in a checklist's `S` column
  and press `Enter` to open it, wherever the cursor is. Without one typed,
  `Enter` opens nothing;
- on the list, type `*` (or any character) in a checklist's `*` column to
  star it as active, and blank the `*` to unstar it. Starred checklists are
  listed first, their names green when every item is done and red when
  not; unstarred, a checklist goes back to its place. Starred checklists
  cannot be moved with `PF10` / `PF11`, and unstarred ones move past them;
- on a checklist, type `X` beside an item to check it off, or blank the
  `X` to uncheck it. Items still to do are red, those done green;
- type over a name or an item to change it, or blank it to remove it (a
  checklist's items go with it). Nothing is saved until it is confirmed:
  the next key shows the changes and removals, with each removed
  checklist's item count, and everything else typed alongside; `PF4`
  there saves it all (then, if the key was `Enter`, opens the checklist
  selected), `PF3` goes back with it all still typed, to change, and
  `PF12` discards it all.

`PF10` and `PF11` act on the checklist selected, or with none selected,
the one the cursor is on; on a checklist, on the item the cursor is on.
Selecting more than one checklist is refused, with the selections left to
fix.

Whatever is typed is saved with the next key, whichever key it is, except
that a name or item typed over or blanked asks for confirmation first (and
the key, unless it is `Enter`, does nothing else), and so does `PF3` with
anything typed. If a mark is anything but `X` or blank, nothing is saved
and what was typed is left on the screen to fix.

- `Enter`: save; on the list, open the checklist selected (unless it is
  being removed)
- `PF10` / `PF11`: move a checklist (not a starred one) or an item up /
  down; the cursor goes with it, onto the next page if need be, so the key
  can be pressed again
- `PF6` (on a checklist): uncheck every item, after a confirmation listing
  the items checked; `PF4` there unchecks them, `PF3` goes back
- `PF7` / `PF8`: previous / next page
- `PF3`: back (from a checklist, to the list). With anything typed but a
  selection, it first lists what was typed and asks: `PF4` saves it and
  goes back, `PF12` discards it and goes back, and `PF3` returns to the
  screen with it still typed

Neither screen redraws on a timer, since that would wipe what was typed but
not yet saved.

### The database

The checklists, each user's timer and their recurring tasks are kept in
`-db`, a SQLite
database (in WAL mode, so it comes with `-wal` and `-shm` files beside it
while the server runs, readable only by its owner). Each change is one
transaction, and the checklists are read on every redraw, so every session
of a user sees the same ones.

It was `~/adhd-dash-checklists.db` while it held only checklists. Started
with `-db` at its default (with `-backup` and `-restore` too), the server
renames that one, with its `-wal` and `-shm` files, to `~/adhd-dash.db` if
there is none yet; with both, it uses `~/adhd-dash.db`, says so, and leaves
the old one alone. An older server still running on the old one holds its
lock, and the rename refuses, saying to stop it. Given `-db` explicitly,
nothing is renamed. The old `-checklist-db` flag is gone: a command line
still giving it is refused, so change it to `-db`.

Its tables:

- `checklists`: `id`, `owner` (the user's ID in `-users-file`), `name`,
  `active` (starred), `position`;
- `items`: `id`, `checklist` (its checklist's `id`; removing the checklist
  removes its items), `text`, `done`, `position`;
- `meta`: `last_id`, the highest ID given, so that none is given twice;
- `timers`: `owner` (the user's ID), `until` (to a time of day), `total_ns`
  and `end_ns` (Unix nanoseconds), and `note` (what it is for; added, as
  `Timer`, to a table made before), one row for each user with a timer;
- `recurring`: `id` (never reused), `owner` (the user's ID), `title`,
  `schedule` (`weekly`, `every` or `after`), `days` (for `weekly`, a bit
  for each day of the week, Sunday's 1), `weeks`, `every_days`,
  `at_minute` (minutes after midnight), `start` and `due` (`yyyy-mm-dd`),
  and `hide_until_due` (1 to keep it off the dashboard until due; added,
  as 0, to a table made before).
  A user's recurring tasks are removed with them, and at startup any of a
  user no longer there;
- `returns`: `owner` (the user's ID) and `card` (its Trello ID), a card to
  go back at midnight, `at_list` (the ID of the list it was put on),
  `board_id`, `board`, `list_id` and `list` (where it goes back to), and
  `day` (`yyyy-mm-dd`, going back as it starts). They are removed with their
  user as recurring tasks are. For a task on a tasklist, this is kept with
  the task;
- `card_homes`: `owner`, `card`, `board_id`, `board`, `list_id` and `list`,
  the list each open card was last seen on (a temporary one only if the
  card stays there), for users with a temporary Trello list. They are removed with their user too.

Checklists kept as JSON, as they were before, in `-checklist-json` are
imported once at startup, IDs and all, and the file is renamed with
`.imported` added. If any of their IDs is already in the database, the
server refuses to start, saying so, and leaves the file as it is.

To look at or back up the database while the server runs, use `sqlite3`
(`.backup` makes a consistent copy); copying the `.db` file alone may miss
changes still in its `-wal` file.

A checklist's heading says how many other sessions of this server (its
user's, logged in elsewhere) have it open too, e.g. `(1 other session viewing)`. Like the rest of the screen, it
is as of the last key pressed.

IDs are unique across the file. Changes are made by ID, and only to what
was typed over, so two sessions changing the same checklist do not undo
each other's work, except where both typed over the same entry.

## Where the data comes from

### Busy light

The server drives the Luxafor flags attached to its machine itself, with
go-busy-indicator's logic brought in (`busy-indicator` is no longer needed,
and should not run beside it, or the two will fight over the flag). The
light is lit by the users marked with `Y` under `Flag` in the user editor:

- **red** from two minutes before one of their meetings to two minutes
  after, by their calendar's agenda (see [Agenda](#agenda)): all-day and
  out-of-office events do not count, nor do meetings of more than four hours
  (day-blockers) or under two minutes (spam);
- set by hand by any of those users: `busy` (`red`, `PF1`) forces it red,
  `green` forces it green, until another of these; `off` (`PF2`) turns it
  off until the meetings under way end. On `-control-port`, `KEY b`,
  `KEY g`, `KEY o` and `KEY .` do the same (`.` decides afresh), as
  go-busy-indicator's `busy` command sends them; anything else is ignored.

Every other user has a **busy state of their own**, by the same rules from
their own calendar, and set by their own `busy`, `green` and `off` (`PF1`,
`PF2`), which touch nothing but it. It is what their banner and title row
show; it is kept, in memory, across their sessions until the server
restarts. Whether a user controls the light is read afresh at every redraw,
so a change in the user editor applies at once.

With no user marked, the light is kept off, and its controllers' banner
with it. The
light is decided every 15 seconds, and at every key; the calendars are read
every `-agenda-refresh`, so a meeting added to one shows within that. The
flag is driven dimly (red is `20,0,0`), and an unchanged color is sent twice
and then not again until it changes. A flag can be plugged in and out while
the server runs; with none, the server logs it once, and the banner's line,
for users who control the light, says `(busy light: no Luxafor flag
attached)`. `-externalrgb` runs a command for another light at each change,
at full brightness (`255 0 0` red, `0 255 0` green, `250 0 250` off),
given ten seconds.

**A Stream Deck Mini** (six keys, the original or the MK.2) attached to the
server's machine is the light's buttons, as the `sd` program's were, but
setting the light directly rather than running `busy.raku`:

| Key | Sets the light |
|---|---|
| Busy | red, as `busy` / `PF1` |
| Free | off until the meetings under way end, as `off` / `PF2` |
| Green | green, as `green` |
| (blank) | |
| (blank) | (was Agenda) |
| Remind | nothing: each press turns its picture between "no reminder" and "reminder", a reminder to oneself |

The keys show `sd`'s pictures, built into the server, with their labels
under them (in Go Mono, for Liberation Mono). The deck is set to full
brightness when found, can be plugged in and out while the server runs
(it is looked for every 5 seconds, and its absence logged once), and is
blanked when the server stops. Remind's picture starts as "no reminder"
each time the deck is found.

On Linux the flag and the deck need udev rules, for the server's user to
open them:

    SUBSYSTEM=="hidraw", ATTRS{idVendor}=="04d8", ATTRS{idProduct}=="f372", MODE="0660", GROUP="plugdev"
    SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0fd9", ATTRS{idProduct}=="0063", MODE="0660", GROUP="plugdev"
    SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0fd9", ATTRS{idProduct}=="0090", MODE="0660", GROUP="plugdev"

The `sd` program should not run beside the server, or both will drive the
deck.

Every screen but the login screen also shows the state in its title row:
black on red across the whole row while the light is red, black on green
while it is green, and unchanged while it is off or no one controls it.
(On the dashboard it runs on into the busy banner below, the same color,
with no gap.) A restricted user's title row is never colored. A screen
that does not redraw on a timer shows a change of state at the next key.
For every user, the line under the banner is their own next meeting, from
their calendar alone, and is blank for a user with none.

### Agenda

Each user connects their own Google calendar, and chooses which of its
calendars to show. Their authorization and choices are kept in their entry
in `-users-file` (readable only by its owner). A user with none connected,
or none chosen, sees no agenda section on the dashboard, and the tasks get
the room.

**Once, an admin sets up the OAuth client** every user connects through:
admin menu option `5`. The screen lists the steps: in the Google Cloud
console, create a project, enable the Google Calendar API, set up the
consent screen (Internal for a Workspace domain's own users; otherwise
External, and *Publish app*, since in Testing an authorization lasts only 7
days), and create a client of type **Web application**, whose authorized
redirect URI is the web site's `google/callback` (the screen shows it, once
the site's address is set on option `6`, e.g.
`https://adhd.example.com/google/callback`). Paste its ID (two rows are
there for it) and secret, and press `Enter`. The secret is never shown.
Leaving the secret blank keeps the one set; blanking both removes the
client. Replacing or removing a client that users are connected through
asks first, as they will each have to connect again.

```json
{"users": [{"id": 1, "name": "admin", "google": {"client_id": "...",
  "refresh_token": "...", "calendars": [{"id": "you@example.com",
  "name": "you@example.com", "alias": "me"}]}, ...}],
 "google_client": {"client_id": "....apps.googleusercontent.com",
  "client_secret": "..."}}
```

**Each user then connects on the web site** (see [Web site](#web-site)),
which must be served and have its address set. Option `2` on the `settings`
screen shows the steps:

1. In a browser, go to the site's `google` page, e.g.
   `https://adhd.example.com/google`.
2. Sign in there with the same user name and password as on the terminal.
3. Choose *Connect*, and at Google allow read-only access to your calendars
   (the dashboard asks for `calendar.readonly`). If the client is published
   but not verified, Google warns first: choose *Advanced*, then continue.
   Google sends the browser back to the site, which stores the
   authorization in your entry and says *Connected*, with a *Go to the
   terminal* button: a link to the site's `3270/`, where the web server in
   front is expected to serve a browser terminal for this server.
4. Back on the terminal, press `Enter`, to go on to choosing calendars.

Once connected, the screen lists every calendar on your Google calendar
list, your own already marked to show, followed by blank rows filling the
page:

- type `X` in the left column to show a calendar, blank it to stop;
- type an alias, up to 10 characters (no commas or brackets), to have its
  events shown as `[alias] title`;
- a calendar not on your list (someone else's shared with you, say) can be
  typed by its ID on a blank row, across both of the row's lines, with an
  alias; it is checked with Google when you press a key, and then added;
- a long name takes two rows.

`Enter` saves the choices. `PF3` goes back; with choices not saved, it
asks first, and a second `PF3` leaves without saving them. `PF7` / `PF8`
page, `PF5` reads your calendar list again, `PF9` shows the steps for
connecting again on the web site, keeping the choices (`Enter` there waits
for the new authorization; `PF3` goes back), and `PF6` disconnects, after a confirmation: your
authorization and choices are removed and Google is asked to withdraw it.

Each user's calendars are read every `-agenda-refresh` while any of their
sessions is showing them, and that agenda is shared by their sessions; one
not used for three intervals is dropped. If a fetch fails, the last agenda
stays up, marked stale. If Google refuses the authorization (it was
withdrawn, or the client changed), the agenda says to reconnect in
`settings`.

Cancelled events and events you declined are left out, as the busy indicator
does.

A meeting others were invited to, every one of whom declined, has a red
`X` before its title (after its calendar alias, if it has one: `[work] X
Standup`) wherever it is shown: the agenda, the next meeting or meetings under way
below the banner, and the calendar's day list. Rooms and other resources
are not counted as people. When Google leaves the guest list out (for an
event with very many guests), there is no telling, and nothing is marked.
A meeting on more than one of your calendars is marked only if every copy
is. It still counts as a meeting for the busy light.

The token refresh is go-busy-indicator's `gauth` package, imported rather
than copied; the authorization flow, the calendar list and event reading
are in `internal/google`.

`-agenda-file` takes a JSON list, shown to every user in place of their
Google calendars, for trying the dashboard without Google:

```json
[{"summary": "Standup", "start": "2026-09-27T09:00:00-06:00",
  "end": "2026-09-27T09:15:00-06:00", "all_day": false, "calendar": "work",
  "others_declined": false}]
```

`calendar` is optional; it is shown in brackets as an alias is.
`others_declined`, optional, marks the meeting with the red `X`.

### Weather

The weather screen's forecasts and air quality, the dashboard's weather
now, and the places weather locations name,
come from [Open-Meteo](https://open-meteo.com/), which needs no account or
API key; the server reaches it over HTTPS at `api.open-meteo.com`,
`air-quality-api.open-meteo.com` and `geocoding-api.open-meteo.com`. Its
data is under CC BY 4.0, so the weather screen credits it. A place's
forecast is read when a dashboard or weather screen first shows it, and
kept in memory for 30 minutes, shared by every session showing that place
in the same units; after that, the next redraw reads it again in the
background, showing the old one until the new arrives. A failed read is
tried again after a minute. The air quality, forecast and measured, is
read with the forecast, each time, but its failing does not hold the
forecast back: the new forecast is kept, with the air quality read
before. A place no session has shown for an hour is dropped. A location
is looked up only when a user saves a new one in their preferences; the
place found is kept with the user, so the forecast does not depend on
looking it up again.

A user's own PurpleAir sensor is read from PurpleAir, at
`api.purpleair.com`, with the API key they set, sent in the request's
`X-API-Key` header. Its reading is kept in memory for 30 minutes, shared
by the user's sessions (and anyone's using the same sensor and keys), as
forecasts are, and read again in the background after that; a failed
read keeps the last reading, and is tried again after a minute. Each read
asks for seven fields (name, when last seen, inside or outside, humidity,
both channels' fine particles, and which channels are downgraded):
PurpleAir charges points for each field read, so with the dashboard up,
a sensor costs 48 reads a day. A PurpleAir sensor measures fine
particles (PM2.5), not an air quality index, and reads high; the index
shown is worked out as the EPA's Fire and Smoke Map does: the fine
particles (`pm2.5_cf_1`) of the channels not downgraded, averaged, then
corrected with the sensor's humidity by the EPA's US-wide correction for
PurpleAir sensors (Barkjohn et al., 2021, with its 2023 extension for
wildfire smoke), then put on the US air quality index by the EPA's
breakpoints for fine particles (as revised in 2024). Ozone, which
PurpleAir does not measure, is left out. The correction is made for
sensors outside; one registered as inside is corrected the same, and
shown as `indoors`.

The air quality measured now comes from [AirNow](https://www.airnow.gov/),
the EPA's network of air quality monitors, at `www.airnowapi.org`, once
an admin sets its API key on admin menu option `11`. A key is free, from
<https://docs.airnowapi.org/>; it is kept in `-users-file`, as
`"airnow_key"`, shown on that screen, and never logged. Saving one asks
AirNow for Denver's air quality with it: a key AirNow refuses is not
kept, and one that cannot be checked, AirNow being out of reach, is kept
anyway, the screen saying so. Blanking it removes it. AirNow is asked
only for places in the United States, Puerto Rico, Canada and Mexico,
through its current-observations-by-location service
(`observation/current/ziplatLong`, which replaced `observation/latLong/current`
when that was retired on October 1, 2026). For each pollutant (ozone,
fine and coarse particles, nitrogen dioxide and others), it gives the
reading of the nearest monitor within the search radius AirNow sets for
the place's reporting area (50 miles for some); the index shown is the
worst of them, by the EPA's NowCast, with the reporting area's name. AirNow
allows about 500 requests an hour for a key; the server makes one for
each place shown, each time its forecast is read again.

### Web site

Google asks an app that reads its users' calendars for a home page, a
privacy policy and terms of service before it verifies the app. The server
serves them itself, over plain HTTP on `-http-port` (3280), on `-host`:

- `/`: what the dashboard is and does, and what it does with a Google
  calendar;
- `/privacy`: the privacy policy, written for this kind of service, run by
  an organization for its own users: what is kept (accounts, checklists,
  Google authorizations, chat, records of use), who sees it, how long it is
  kept, and the statement Google requires, that Google user data is used
  under the Google API Services User Data Policy's Limited Use
  requirements;
- `/terms`: the terms of service: accounts, acceptable use, monitoring by
  administrators, the Google calendar, and the service provided as it is;
- `/google`: where a user signs in, with their terminal user name and
  password, and connects their Google calendar (see [Agenda](#agenda));
- `/trello`: the same, for linking their Trello account (see
  [Tasks](#tasks));
- `/api/KEY/tasks`: a user's tasks, for another program (see [API](#api)).

They are meant to be reached at an HTTPS address: served over it by the
server itself, with a TLS domain (see [TLS](#tls)), or through a web
server in front (a reverse proxy such as nginx or Caddy, terminating TLS on
port 443 and passing requests to port 3280). The server never sees that
address, so
an admin types it on admin menu option `6`: `Public address`, e.g.
`https://adhd.example.com/`, with the `Organization` running the service
and a `Contact email`, which the policy and terms name. Every link on the
pages, and each page's canonical address, uses the public address; until
it is set they link by path. The screen lists the three pages' public
addresses, for the Google consent screen's Branding page. The settings are
kept in `-users-file`; blanking all three removes them.

Every request to the web site and the API is logged in the server's log (the
journal, when installed), over HTTP and HTTPS, and on the port that sends
browsers to HTTPS: the address it came from, the method and path, the status
and size of the reply, and how long it took. For example:

```
web: 192.0.2.7 https GET "/api/***/tasks?..." 200 1834B 12ms user="dana"
web: 192.0.2.9 https GET "/wp-login.php" 404 19B 0s
```

An API key is logged as `***`, with whose it was after `user=`; a `404` with
none is a wrong key. So is anything else in a path long enough to be a key.
What follows a `?` is not logged, only that there was something. Web
terminal pages, on their own port, are not logged, nor are requests refused
before they are read, such as those with a bad TLS handshake.

The pages run no scripts, and are sent with a strict
`Content-Security-Policy` and the usual headers against framing and
sniffing. The public ones answer only `GET` and `HEAD`. Signing in follows
the terminal's rules (the default admin password is refused, and so is a
restricted user), and is recorded in the audit log with `via=web` and the
address it came from. An `X-Forwarded-For` header is ignored: the browser
can put anything in it, so behind a proxy, the address logged is the
proxy's. Five
failed sign-ins as one name within 15 minutes stop that name signing in
here until the oldest is 15 minutes old. A sign-in lasts 30 minutes, in
memory, kept by an `HttpOnly`, `SameSite=Lax` cookie (`Secure` when the
address is `https`) sent only to the `/google` pages. Forms are accepted
only from the site's own origin, and signing out takes the session's own
token. A connection begun at Google is good for one return, within 10
minutes, to the browser session that began it. The privacy policy and terms are a starting
point: have whoever handles your organization's legal matters read them.

### API

A user can let another program, such as ChatGPT, read their current tasks.
Option `8` on the `settings` screen makes an API key with `PF5` and shows
the address to give the program, which has the key in it:

```
https://adhd.example.com/api/KEY/tasks
```

Copy it then: only a hash of the key is kept, as `api_key_hash` in
`-users-file`, so it cannot be shown again. `PF5` again replaces the key,
and `PF6` removes it, each asking first; the old address stops working at
once. Changing the password does not change the key. The screen needs the
web site's address to be set (see [Web site](#web-site)), and the program
must be able to reach it: ChatGPT reads it from the internet.

The reply, to a `GET`, is JSON: the tasks the dashboard lists, in its order,
without the starred checklists. Those are the ones on the Trello lists and
tasklists shown, then the recurring tasks due or due later today.

```
{
  "user": "joelle",
  "now": "2026-12-29T15:00:00-07:00",
  "tasks": [
    {
      "title": "Call the bank",
      "source": "trello",
      "list": "Work / Today",
      "tag": "work",
      "due": "2026-12-28",
      "overdue": true,
      "moves_back_at_midnight_to": "Home / Errands"
    }
  ]
}
```

With `?all=1` after the address, it is every task: also those on tasklists
not shown, after the ones that are, and every recurring task, however far
off or hidden until it is due. Trello cards are still only those on the
lists chosen, the server keeping no others.

`source` is `trello`, `tasklist` or `recurring`. `due` is a date, or a date
and time if the task has a time; what a task does not have is left out. A
recurring task's is when it next comes due, or if it is due now and not
done, when it did. Times are in the user's time zone. Trello tasks can be
fifteen minutes old, as on the task screen; if they are older, the reply
waits for them to be read, up to 20 seconds. If some could not be read,
`warning` says that the list may be incomplete, and the server's log says
why.

The address is as good as a password for reading the tasks: anyone who has
it can read them. A program given it may keep it, and a web server in front
of this one may write it in its access log. It cannot change anything, or
read the calendar, checklists or a card's notes. A wrong key gets a `404`,
as any address that is not there does. A restricted or new user's key does
not work.

### TLS

With a TLS domain, set on admin menu option `9`, the server keeps its own
certificates, from Let's Encrypt, and needs no web server in front. The
domain is kept in `-tls-domain-file`, a plain text file holding the names,
one per line (or separated by commas or spaces); with no file, or none in
it, there is no TLS. Setting or clearing it takes effect at once, for new
connections; sessions connected stay as they were. Turning TLS on or off
asks first, since every terminal connecting must then change. If the
server cannot open the ports TLS needs, the domain is not set, and at
startup, a domain whose ports cannot be opened stops the server rather
than leaving it unencrypted: remove the file to start without TLS. With a
domain:

- `-port` speaks TLS from the first byte (connect with `x3270
  L:adhd.example.com:3270`, or a client's "SSL/TLS" setting; STARTTLS is not
  offered, and a client not using TLS is refused);
- the web pages are served over HTTPS on `-https-port` (443), and the admin
  menu's `Public address` is still set to the address they are reached at;
- `-acme-http-port` (80) answers Let's Encrypt, and sends anything else to
  HTTPS.

A certificate missing at startup is got then, and each one is renewed in
the background a third of its lifetime before it expires (30 days of a
90-day one), retrying until that works. For Let's Encrypt to give one, the
domain must resolve to this machine, and it must be reachable there on 443
(`tls-alpn-01`) or 80 (`http-01`); 3270 is no use for that. When getting
one fails, the log says so once, and Let's Encrypt is not asked again for
30 minutes, however many clients connect meanwhile (each then refused with
the reason), since it stops trying a name for a while after five failures
in an hour. `PF5` on the TLS screen, or setting the domain again, asks at
once. autocert's "no viable challenge type found" means both ways failed:
Let's Encrypt could not reach this server as the domain on 443 or 80,
because the domain's DNS points elsewhere, something else (such as the web
server that was in front) answers there, or the ports are not forwarded or
are firewalled. The log says at
startup, and each day, when each certificate expires, warning when one has
under 14 days left, since renewal has failed by then. The TLS screen shows
each domain's certificate's expiry too. A domain removed is still renewed
in the background until the server restarts. The certificates are
kept in `-tls-dir`, readable only by the server's user; it is not backed
up, since they can be got again.

A client that names no server (sends no SNI), as many TN3270 emulators do
not, is given the first domain's certificate. The `-host` given is used for
all the ports, `-control-port` and `-http-port` included: with `-host
0.0.0.0`, set `-http-port 0`, and leave `-control-port` off or firewalled.
Served directly, a request's `X-Forwarded-For` is whatever the browser
sent, and is recorded as such in the audit log.

Moving from a web server in front that kept its own certificate, such as
Caddy, its certificate can be imported first, so that the server has one
before the domain's DNS points at it (otherwise it gets one as soon as it
does). Caddy keeps them under its data directory, by default
`~/.local/share/caddy` for the user it runs as (`/var/lib/caddy/.local/share/caddy`
for Ubuntu's package):

```
d=/var/lib/caddy/.local/share/caddy/certificates/acme-v02.api.letsencrypt.org-directory/adhd.example.com
sudo install -o adhd-dash -m 600 $d/adhd.example.com.crt $d/adhd.example.com.key /var/lib/adhd-dash/
sudo -u adhd-dash env HOME=/var/lib/adhd-dash adhd-dash \
    -tls-import-cert /var/lib/adhd-dash/adhd.example.com.crt -tls-import-key /var/lib/adhd-dash/adhd.example.com.key
sudo rm /var/lib/adhd-dash/adhd.example.com.crt /var/lib/adhd-dash/adhd.example.com.key
```

It is imported for each name it is for (and for a domain in
`-tls-domain-file` it is good for by a wildcard), so it can be imported
before the domain is set. It must be unexpired, and match the key; one in
`-tls-dir` expiring no sooner is kept instead. The import takes ECDSA and
RSA keys. Its renewals reuse its key. Installed with
`install-ubuntu.sh`, the server may bind 80 and 443 as its own user.

### Web terminal

The server can run [web3270](https://github.com/moshix/web3270), moshix's
TN3270 terminal in the browser, so that the dashboard can be used without
an emulator. `install-ubuntu.sh` installs it as `/usr/local/bin/web3270`
(4.2.9, checked against its SHA-256; `--no-web3270` skips it). It is
released as programs only, under moshix's own license, MSL-1.0, which
among other things does not allow its use in some countries: read it
before enabling it.

Enabled on admin menu option `10` (kept in `-web3270-file`), it runs while
there is a TLS domain and the program is installed, and is restarted when
the domain changes, and when it exits (after 5 seconds, doubling up to 5
minutes while it keeps failing). It is started:

- in kiosk mode (`-lock`), able to connect only to this server;
- listening over plain HTTP on `127.0.0.1:3271` (`-web3270-port`), which
  only this machine can reach;
- connecting to `127.0.0.1:3272` (`-web3270-tn3270-port`), a TN3270 port
  the server opens for it on the loopback address. web3270 speaks TN3270
  only unencrypted, so it cannot use the TLS port; its traffic stays on
  this machine.

Browsers reach it at `https://<domain>:32700/web3270`
(`-web3270-proxy-port`), through a proxy in the server, with the server's
certificate, and from the HTTPS site at `/3270`, which sends them there.
The proxy passes WebSockets through and keeps the address the browser
asked for, which web3270 checks a WebSocket's origin against. It tells
web3270 who each browser is (`X-Forwarded-For`, dropping any the browser
sent), and web3270 trusts that only from `127.0.0.1`, for its limit of 5
connections from one address. The server, though, sees each web terminal
session as coming from `127.0.0.1`: in the activity viewer, the log and the
audit log, and for the connection limits, so that all web terminal sessions
together are held to `-max-connections-per-ip`. web3270's own output goes to the server's log, each line marked
`web3270:`. It is stopped when the server is.

### Tasks

Each user links their own Trello account, and chooses which of its lists'
cards are their tasks, with a short tag for each list, shown in brackets
before its tasks. The token and choices are kept in their entry in
`-users-file`. A user with none linked, or no list chosen, has no tasks:
the dashboard lists only their recurring tasks and starred checklists, and
the task screen (`tasks`, `PF10`) lists only their recurring tasks. (`~/.task.yaml` is no longer read.)

**Once, an admin sets the Trello API key** every user links through: admin
menu option `7`. The screen lists the steps: signed in to Trello, go to
`trello.com/power-ups/admin`, make a Power-Up (named `exec-3270`) in a
workspace, generate its API key, and add the web site's address (shown on
the screen) under *Allowed origins*. Type the key and press `Enter`; its
secret is not needed. Replacing or removing a key that users are linked
through asks first, as each will have to link again.

**Each user then links on the web site** (see [Web site](#web-site)).
Option `3` on the `settings` screen shows the steps:

1. In a browser, go to the site's `trello` page, e.g.
   `https://adhd.example.com/trello`.
2. Sign in there with the same user name and password as on the terminal
   (one sign-in serves both this page and the Google one).
3. Choose *Link*, and at Trello allow access to your boards (read and
   write, not expiring). Trello sends the browser back to the site with the
   token in the address's `#fragment`, which only the browser sees; a short
   script on that page posts it to the server, which checks it with Trello,
   stores it in your entry, and says *Linked*. Without scripts, the page has
   a field to paste the token into. The address Trello sends the browser
   back to carries a random value made when you chose *Link*, which only
   your sign-in knows; the page takes no token without it, so another site
   cannot send your browser there with a token for its own Trello account.
   A link is good for 10 minutes and one try.
4. Back on the terminal, press `Enter`, to go on to choosing lists.

The screen then lists every open list of every open board, as
`Board / List`:

- type `X` in the left column to show a list's cards as your tasks, blank
  it to stop;
- type a tag, up to 10 characters (no spaces, commas or brackets), for its
  tasks to be shown with, as `[tag] title`; a list with none shows its
  tasks untagged;
- type `T` in the `T` column to make a list temporary: cards moved to it go
  back at midnight (it needs its `X` too);
- a list chosen that Trello no longer has is shown in red, `(gone from
  Trello)`, to unchoose.

`Enter` saves the choices. `PF3` goes back, asking first if they are not
saved. `PF7` / `PF8` page, `PF5` reads the lists again, `PF9` shows the
steps for linking again (keeping the choices), and `PF6` unlinks, after a
confirmation: the token and choices are removed, and Trello is asked to
withdraw the token. Deleting a user does the same.

Lists are kept by Trello's IDs, so a board or list renamed keeps working
(its old name is shown until it is chosen again). Tasks are listed in the
order of the lists on the screen, then the cards' order on each list,
each with its list's tag; they are not numbered. A new task
(`PF4` on the task screen) is added at the bottom of one of the lists
chosen.

Each user's tasks are kept in memory for 15 minutes, shared by their
sessions. When they are older than that, the next redraw starts fetching
them again in the background (one request per list) and goes on showing
the old ones until the new arrive. Adding or completing a task changes them
at once and starts a fetch in the background. If a fetch fails, the old
tasks are kept, the task heading says they are stale and why, and the fetch
is tried again after a minute.

### Limits

A connection over `-max-connections` in all, or `-max-connections-per-ip`
from one address (an IPv6 address counted by its /64), is closed before
anything is sent to it. Connections from this machine are counted like
any other, as the web terminal's sessions all come from it: a flood can
fill every place, locking out an admin too, until it ends. Refusals are
logged at most once every 10 seconds, with a count of those not logged.

Telnet and TN3270E negotiation must finish within 30 seconds, and the login
screen waits `-login-timeout`; with the caps, that bounds how many
connections a client can hold and for how long.

A client that goes away without closing its connection (a laptop shut, a
network dropped, a firewall discarding what is sent to it) is disconnected
after about a minute without acknowledging anything, on the TN3270 port and
the web terminal's proxy alike, and its session ends as a lost connection.
A connection doing nothing is probed every 10 seconds after 20 seconds idle;
one being sent redraws must acknowledge them within a minute. Without this
the kernel goes on retransmitting for a quarter of an hour or more, and the
session stays meanwhile in the activity viewer and the connection limits.
On systems other than Linux and macOS only the probes apply.

At most 4 passwords are checked (or hashed, in the user editor) at once:
each check uses 64 MiB, on purpose, so many logins at once could otherwise
exhaust the server's memory. A login waits up to 10 seconds for its turn;
if it does not get one, the screen says the server is busy, and it does not
count as a wrong try.

### Screen text

Much of what the screens show was written by someone else: calendar
invitations, Trello cards, chat messages, checklists, user names. Before a
screen is sent, every character that the terminal's code page would encode
to anything but a byte it shows (3270 orders such as start-field or
set-buffer-address, other controls, and FF, the telnet IAC byte) is replaced
with `?`, so text cannot redraw, add fields to, or break into the screen of
whoever reads it. User names may not hold control characters at all.

## Layout

- `main.go`: background watchers and the accept loop; beside it,
  `options.go` (the flags), `stores.go` (the database), `legacy.go` (files
  under their old names) and `maintenance.go` (backups, restoring and
  importing certificates).
- `internal/session`: per-connection TN3270 session and dashboard rendering.
- `internal/busy`: the busy light's logic and control port, and each
  other user's busy state.
- `internal/luxafor`: the Luxafor flag's USB driver.
- `internal/streamdeck`: the Stream Deck Mini's USB driver, its keys'
  images, and the busy light's buttons.
- `internal/agenda`: each user's periodically refreshed calendar cache.
- `internal/google`: connecting a Google calendar: the OAuth flow and the
  calendar list.
- `internal/web`: the web pages: home, privacy policy and terms.
- `internal/tasks`: the tasks from Trello, cached, and the task program's
  configuration.
- `internal/faketrello` and `cmd/fake-trello`: a stand-in for the Trello
  API, with made-up cards, for trying the task screens out.
- `internal/checklist`: the checklist file.
- `internal/tcpconn`: the keepalives and retransmission limit that drop a
  connection whose client has gone away without closing it.
- `internal/weather`: the hourly forecasts, their air quality, and the
  places they are for, from Open-Meteo, and the air quality measured, from
  AirNow and users' PurpleAir sensors, cached.

Telnet/TN3270E negotiation is
[`github.com/jmaslak/go-3270e`](../go-3270e).
