package domain

import (
	"regexp"
	"strings"
)

const (
	maxLineRunes = 300
	wordEdges    = "()<>[]{}\"'`.,;:!?"
)

var (
	labelPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	digitsOnly   = regexp.MustCompile(`^[0-9]+$`)
	lettersOnly  = regexp.MustCompile(`^[a-z]{2,}$`)
	// commonTLDs make a two-label word a link, such as example.com; Node.js or Go 1.22 stay words.
	commonTLDs = map[string]bool{
		"com": true, "org": true, "net": true, "io": true, "dev": true, "app": true, "ai": true, "co": true,
		"me": true, "info": true, "biz": true, "xyz": true, "online": true, "site": true, "tech": true,
		"ru": true, "de": true, "uk": true, "us": true, "eu": true, "ly": true, "gg": true, "to": true,
	}
	// techNames are product names that look like domains.
	techNames = map[string]bool{"asp.net": true, "ado.net": true, "vb.net": true, "socket.io": true}
)

// PlainLine makes agent text safe to post: no links, since Slack turns a bare domain into one;
// one line; at most maxLineRunes runes.
func PlainLine(s string) string {
	words := strings.Fields(s)
	kept := make([]string, 0, len(words))
	for _, word := range words {
		if !isLink(word) {
			kept = append(kept, word)
		}
	}
	runes := []rune(strings.Join(kept, " "))
	if len(runes) <= maxLineRunes {
		return string(runes)
	}
	return strings.TrimSpace(string(runes[:maxLineRunes-1])) + "…"
}

// isLink is true for a word with a scheme or www., an IPv4 address, or a host of three labels or a common top-level domain.
func isLink(word string) bool {
	w := strings.ToLower(strings.Trim(word, wordEdges))
	if strings.Contains(w, "://") || strings.HasPrefix(w, "www.") {
		return true
	}
	host, _, _ := strings.Cut(w, "/")
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	host, _, _ = strings.Cut(host, ":")
	labels := strings.Split(host, ".")
	if len(labels) < 2 || techNames[host] {
		return false
	}
	numeric := 0
	for _, label := range labels {
		if !labelPattern.MatchString(label) {
			return false
		}
		if digitsOnly.MatchString(label) {
			numeric++
		}
	}
	if len(labels) == 4 && numeric == 4 {
		return true
	}
	tld := labels[len(labels)-1]
	return lettersOnly.MatchString(tld) && (len(labels) >= 3 || commonTLDs[tld])
}
