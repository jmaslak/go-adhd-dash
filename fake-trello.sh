#!/bin/bash
set -euo pipefail

#
# Copyright (C) 2026-2027 Joelle Maslak
# All Rights Reserved - See License
#

# Runs the server with go run against a fake Trello (cmd/fake-trello),
# a fake agenda and the hardware off, with every data file in a scratch
# directory, so that a live instance's files and ports are left alone.
# Log in as demo, password dashdemo. The scratch directory, users file and
# database too, is kept between runs; the fake Trello's cards start afresh
# each time.

dir="${FAKE_DIR:-fake-run}"     # scratch directory for every data file
port="${PORT:-3299}"            # TN3270 port to connect to
trello="${TRELLO_ADDR:-127.0.0.1:3298}"

cd "$(dirname "$0")"
mkdir -p "$dir"

# The fake agenda: a meeting on now, others coming up.
python3 - "$dir/agenda.json" <<'PY'
import json, sys, datetime as dt
now = dt.datetime.now().astimezone().replace(second=0, microsecond=0)
def ev(summary, start, mins, cal, all_day=False):
    return {"summary": summary, "start": start.isoformat(),
            "end": (start + dt.timedelta(minutes=mins)).isoformat(),
            "all_day": all_day, "calendar": cal}
json.dump([
    ev("Standup", now - dt.timedelta(minutes=10), 30, "work"),
    ev("1:1 with manager", now + dt.timedelta(minutes=12), 30, "work"),
    ev("Dentist", now + dt.timedelta(hours=3), 60, "home"),
    ev("Planning", now + dt.timedelta(hours=20), 60, "work"),
], open(sys.argv[1], "w"), indent=1)
PY

# The fake Trello is built, not run with go run, so that stopping it on
# the way out stops it, and not only the go command in front of it.
go build -o "$dir/fake-trello" ./cmd/fake-trello
"$dir/fake-trello" -addr "$trello" -users-file "$dir/users.json" &
fake_pid=$!
trap 'kill "$fake_pid" 2>/dev/null || true' EXIT

# Readying the users file comes before it listens: wait for it.
for _ in $(seq 1 50); do
    if curl -sf -o /dev/null "http://$trello/1/members/me?key=fake-trello-key&token=fake-trello-token"; then
        break
    fi
    if ! kill -0 "$fake_pid" 2>/dev/null; then
        echo "fake-trello did not start" >&2
        exit 1
    fi
    sleep 0.2
done

go run . \
    -port "$port" \
    -http-port 0 \
    -flag=false -streamdeck=false \
    -trello-url "http://$trello/" \
    -agenda-file "$dir/agenda.json" \
    -users-file "$dir/users.json" \
    -db "$dir/adhd-dash.db" \
    -audit-log "$dir/audit.log" \
    -checklist-json "$dir/checklists.json" \
    -tls-domain-file "$dir/tls-domain.txt" \
    -tls-dir "$dir/certs" \
    -web3270-file "$dir/web3270.txt" \
    -backup-dir "$dir/backup" \
    "$@"
