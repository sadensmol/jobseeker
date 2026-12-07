#!/bin/sh
# fake-codex-link.sh: answers like fake-codex.sh, but the answer file is a symlink to the prepared answer,
# or a hard link when $HOME/codex.hardlink exists
out=
prev=
for arg in "$@"; do
	[ "$prev" = "-o" ] && out=$arg
	prev=$arg
done
skill=$(printf '%s' "$prev" | grep -oE 'screen-jobs|pick-jobs|update-profile' | head -n 1)
printf '%s\n' "$skill" >> "$HOME/codex.runs"
if [ -f "$HOME/codex.hardlink" ]; then
	ln "$HOME/codex.$skill.output" "$out"
else
	ln -s "$HOME/codex.$skill.output" "$out"
fi
