package tests

import (
	"fmt"
	"strings"
)

// Argv returns the arguments of the latest run of the skill on the backend; no run returns none.
func (f *FakeAgents) Argv(backend, skill string) []string {
	raw := strings.TrimSuffix(string(f.read(fmt.Sprintf("%s.%s.argv", backend, skill))), "\x00")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\x00")
}

// Prompt returns the prompt of the latest run of the skill: the argument after -p for claude, the last one for codex.
func (f *FakeAgents) Prompt(backend, skill string) string {
	args := f.Argv(backend, skill)
	if backend == Codex {
		if len(args) == 0 {
			return ""
		}
		return args[len(args)-1]
	}
	for i, arg := range args {
		if arg == "-p" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
