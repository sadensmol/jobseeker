#!/bin/sh
# fake-claude.sh: $1 is -p, $2 is the prompt "/<skill> Input: <file>. ..."
skill=$(printf '%s' "$2" | sed -n 's|^/\([a-z-]*\) .*|\1|p')
in=$(printf '%s' "$2" | sed -n 's|.*Input: \([^ ]*\.json\).*|\1|p')
printf '%s\n' "$skill" >> "$HOME/claude.runs"
cp "$in" "$HOME/claude.$skill.input"
cat "$HOME/claude.$skill.stdout" 2>/dev/null
exit "$(cat "$HOME/claude.exit" 2>/dev/null || echo 0)"
