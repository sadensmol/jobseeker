package domain

import (
	"regexp"
	"strings"
)

const (
	maxLineRunes = 300
	jsSuffix     = ".js" // no top-level domain is js: Node.js, Vue.js and the like are names
)

var (
	hostRun     = regexp.MustCompile(`[A-Za-z0-9.-]+`)
	digitsOnly  = regexp.MustCompile(`^[0-9]+$`)
	lettersOnly = regexp.MustCompile(`^[a-z]{2,}$`)
	// techNames are product names that look like domains.
	techNames = map[string]bool{"asp.net": true, "ado.net": true, "vb.net": true, "socket.io": true}
)

// PlainLine makes agent text safe to post: no word that holds a link, since Slack turns a bare domain into one;
// one line; at most maxLineRunes runes.
func PlainLine(s string) string {
	words := strings.Fields(s)
	kept := make([]string, 0, len(words))
	for _, word := range words {
		if !holdsLink(word) {
			kept = append(kept, word)
		}
	}
	runes := []rune(strings.Join(kept, " "))
	if len(runes) <= maxLineRunes {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:maxLineRunes-1])) + "…"
}

// holdsLink fails closed: a scheme, www., or any dotted run of host characters that is not a version or a tech name.
func holdsLink(word string) bool {
	lower := strings.ToLower(word)
	if strings.Contains(lower, "://") || strings.Contains(lower, "www.") {
		return true
	}
	for _, span := range hostRun.FindAllStringIndex(lower, -1) {
		host := strings.Trim(lower[span[0]:span[1]], ".-")
		followedBySlash := span[1] < len(lower) && lower[span[1]] == '/'
		if isHost(host, followedBySlash) {
			return true
		}
	}
	return false
}

// isHost is true for an IPv4 address, a dotted name with a letters-only last label, or a dotted name before a '/'.
func isHost(host string, followedBySlash bool) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 2 || techNames[host] || strings.HasSuffix(host, jsSuffix) {
		return false
	}
	numeric := 0
	for _, label := range labels {
		if digitsOnly.MatchString(label) {
			numeric++
		}
	}
	switch {
	case numeric == len(labels):
		return numeric == 4
	case lettersOnly.MatchString(labels[len(labels)-1]):
		return true
	}
	return followedBySlash
}
