#!/bin/sh
# fake-claude-env.sh: keeps the names of the environment variables, then runs fake-claude.sh next to it
env | cut -d= -f1 | sort > "$HOME/claude.env"
exec "$(dirname "$0")/fake-claude.sh" "$@"
