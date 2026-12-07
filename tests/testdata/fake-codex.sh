#!/bin/sh
# fake-codex.sh: the last argument is the prompt "Use the $<skill> skill. Input: <file>. ...";
# the argument after -o is the answer file
out=
prev=
for arg in "$@"; do
	[ "$prev" = "-o" ] && out=$arg
	prev=$arg
done
skill=$(printf '%s' "$prev" | sed -n 's|^Use the \$\([a-z-]*\) skill.*|\1|p')
in=$(printf '%s' "$prev" | sed -n 's|.*Input: \([^ ]*\.json\).*|\1|p')
printf '%s\n' "$skill" >> "$HOME/codex.runs"
cp "$in" "$HOME/codex.$skill.input"
[ -f "$HOME/codex.$skill.output" ] && cp "$HOME/codex.$skill.output" "$out"
exit "$(cat "$HOME/codex.exit" 2>/dev/null || echo 0)"
