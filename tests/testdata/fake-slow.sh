#!/bin/sh
# fake-slow.sh: an agent CLI that hangs, so the job timeout has to stop it
printf 'started\n' >> "$HOME/slow.runs"
sleep 30
printf 'finished\n' >> "$HOME/slow.runs"
