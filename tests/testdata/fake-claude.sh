#!/bin/sh
# fake-claude.sh: the prompt follows -p and names the skill; the input is "Input: <file>.json" in the prompt,
# else the JSON on stdin, else the one JSON object in the prompt itself
prompt=
prev=
for arg in "$@"; do
	[ "$prev" = "-p" ] && prompt=$arg
	prev=$arg
done
skill=$(printf '%s' "$prompt" | grep -oE 'screen-jobs|pick-jobs|update-profile' | head -n 1)
printf '%s\n' "$skill" >> "$HOME/claude.runs"
printf '%s\0' "$@" > "$HOME/claude.$skill.argv"
in=$(printf '%s' "$prompt" | sed -n 's|.*Input: \([^ ]*\.json\).*|\1|p' | head -n 1)
if [ -n "$in" ] && [ -f "$in" ]; then
	cp "$in" "$HOME/claude.$skill.input"
else
	cat > "$HOME/claude.$skill.input"
	if [ ! -s "$HOME/claude.$skill.input" ]; then
		printf '%s' "$prompt" | awk 'BEGIN { RS = "\001" } { s = index($0, "{"); e = 0; for (i = length($0); i > 0; i--) if (substr($0, i, 1) == "}") { e = i; break } if (s > 0 && e > s) printf "%s", substr($0, s, e - s + 1) }' > "$HOME/claude.$skill.input"
	fi
fi
cat "$HOME/claude.$skill.stdout" 2>/dev/null
exit "$(cat "$HOME/claude.exit" 2>/dev/null || echo 0)"
