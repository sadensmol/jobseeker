#!/usr/bin/env bash
# Point the board at the images built by CI (:latest) and start them.
# The pull uses the board user's docker login to ghcr.io (README, section Deploy).
# Never reads, prints or copies a secret.
set -euo pipefail

HOST="${JOBSEEKER_BOARD_HOST:?set JOBSEEKER_BOARD_HOST to <user>@<board-host>; make reads it from ~/.config/jobseeker/board-host when unset (README, section Deploy)}"
cd "$(dirname "$0")/.."

board() {
  local secs="$1"
  shift
  ssh -o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=2 "$HOST" "timeout ${secs} $*"
}

if ! board 10 "grep -q '\"ghcr.io\"' ~/.docker/config.json"; then
  echo "The board is not logged in to ghcr.io. See README, section Deploy." >&2
  exit 1
fi
# compose needs .env, the secrets folder and the Codex login folder: create them empty and private when missing.
board 10 "sh -c 'umask 077 && mkdir -p ~/jobseeker/secrets ~/jobseeker/codex && test -f ~/jobseeker/.env || : > ~/jobseeker/.env'"
scp -o ConnectTimeout=5 -o ServerAliveInterval=5 -o ServerAliveCountMax=2 deploy/compose.yaml deploy/settings.env deploy/updater.sh deploy/chrome-seccomp.json "${HOST}:jobseeker/"
board 20 "sh -c 'echo latest > ~/jobseeker/image.tag'"
board 300 "sh -c 'cd ~/jobseeker && export JOBSEEKER_IMAGE_TAG=\$(cat image.tag 2>/dev/null || echo latest) && docker compose pull jobseeker && docker compose up -d'"
board 20 "docker logs --tail 50 jobseeker"
