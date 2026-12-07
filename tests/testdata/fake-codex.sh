#!/bin/sh
# fake-codex.sh: the last argument is the prompt and names the skill; the argument after -o is the answer file.
# The input is "Input: <file>.json" in the prompt, else the JSON on stdin, else the one JSON object in the prompt
out=
prev=
for arg in "$@"; do
	[ "$prev" = "-o" ] && out=$arg
	prev=$arg
done
skill=$(printf '%s' "$prev" | grep -oE 'screen-jobs|pick-jobs|update-profile' | head -n 1)
printf '%s\n' "$skill" >> "$HOME/codex.runs"
printf '%s\0' "$@" > "$HOME/codex.$skill.argv"
in=$(printf '%s' "$prev" | sed -n 's|.*Input: \([^ ]*\.json\).*|\1|p' | head -n 1)
if [ -n "$in" ] && [ -f "$in" ]; then
	cp "$in" "$HOME/codex.$skill.input"
else
	cat > "$HOME/codex.$skill.input"
	if [ ! -s "$HOME/codex.$skill.input" ]; then
		printf '%s' "$prev" | awk 'BEGIN { RS = "\001" } { s = index($0, "{"); e = 0; for (i = length($0); i > 0; i--) if (substr($0, i, 1) == "}") { e = i; break } if (s > 0 && e > s) printf "%s", substr($0, s, e - s + 1) }' > "$HOME/codex.$skill.input"
	fi
fi
[ -f "$HOME/codex.$skill.output" ] && cp "$HOME/codex.$skill.output" "$out"
exit "$(cat "$HOME/codex.exit" 2>/dev/null || echo 0)"
