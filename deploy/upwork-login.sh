#!/usr/bin/env bash
# Runs on the owner's computer. Opens a browser window on the Upwork login page; the owner
# logs in by hand. The saved login goes into the data volume of the running container (root
# only, where the agents cannot read it), and the local copy is deleted. Never prints a cookie value.
set -euo pipefail

HOST="${JOBSEEKER_BOARD_HOST:?set JOBSEEKER_BOARD_HOST to <user>@<board-host>; make reads it from ~/.config/jobseeker/board-host when unset (README, section Deploy)}"
cd "$(dirname "$0")/.."
SSH_OPTS=(-o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=2)

tmp="$(mktemp -d)"
chmod 700 "$tmp"
trap 'rm -rf "$tmp"' EXIT

go run ./cmd/jobseeker upwork login "$tmp/upwork-session.json"
ssh "${SSH_OPTS[@]}" "$HOST" \
  "timeout 30 docker exec -i -u root jobseeker sh -c 'umask 077 && cat > /data/upwork-login.json.tmp && mv /data/upwork-login.json.tmp /data/upwork-login.json'" \
  < "$tmp/upwork-session.json"
echo "The Upwork login is on the board. Check it: docker exec jobseeker jobseeker upwork search"
