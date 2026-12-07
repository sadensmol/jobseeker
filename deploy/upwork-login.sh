#!/usr/bin/env bash
# Runs on the owner's computer. Opens a browser window on the Upwork login page; the owner
# logs in by hand. The saved login goes to the board's secrets folder, and the local copy
# is deleted. Never prints a cookie value.
set -euo pipefail

HOST="${JOBSEEKER_BOARD_HOST:?set JOBSEEKER_BOARD_HOST to <user>@<board-host>; make reads it from ~/.config/jobseeker/board-host when unset (README, section Deploy)}"
cd "$(dirname "$0")/.."
SSH_OPTS=(-o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=2)

# The container user is uid 1000 (Dockerfile); it must own the mode 600 file to read it.
board_uid="$(ssh "${SSH_OPTS[@]}" "$HOST" 'id -u')"
if [ "$board_uid" != "1000" ]; then
  echo "The board user has uid ${board_uid}, but the container reads the login as uid 1000." >&2
  exit 1
fi

tmp="$(mktemp -d)"
chmod 700 "$tmp"
trap 'rm -rf "$tmp"' EXIT

go run ./cmd/jobseeker upwork login "$tmp/upwork-session.json"
ssh "${SSH_OPTS[@]}" "$HOST" "umask 077 && mkdir -p ~/jobseeker/secrets"
scp "${SSH_OPTS[@]}" "$tmp/upwork-session.json" "${HOST}:jobseeker/secrets/upwork-session.json"
ssh "${SSH_OPTS[@]}" "$HOST" "chmod 600 ~/jobseeker/secrets/upwork-session.json"
echo "The Upwork login is on the board. Check it: docker exec jobseeker jobseeker upwork search"
