package domain

import (
	"regexp"
	"strings"
)

const maxLineRunes = 300

// linkPattern finds links an agent may write: with a scheme or www., a bare IPv4 address, or a host with a path.
var linkPattern = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+|\b\d{1,3}(?:\.\d{1,3}){3}\b\S*|\b[a-z0-9-]+(?:\.[a-z0-9-]+)+/\S*`)

// PlainLine makes agent text safe to post: no links, one line, at most maxLineRunes runes.
func PlainLine(s string) string {
	line := strings.Join(strings.Fields(linkPattern.ReplaceAllString(s, "")), " ")
	runes := []rune(line)
	if len(runes) <= maxLineRunes {
		return line
	}
	return strings.TrimSpace(string(runes[:maxLineRunes-1])) + "…"
}
