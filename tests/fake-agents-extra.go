package tests

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Script installs the testdata script next to the fake CLIs and returns its path.
func (f *FakeAgents) Script(name string) string {
	f.t.Helper()

	return installScript(f.t, filepath.Dir(f.ClaudeBin), name)
}

// AnswerRaw makes the backend answer the skill with raw: claude prints it, codex writes it as its answer file.
func (f *FakeAgents) AnswerRaw(backend, skill string, raw []byte) {
	f.t.Helper()

	if backend == Codex {
		f.write(fmt.Sprintf("codex.%s.output", skill), raw)
		return
	}
	f.write(fmt.Sprintf("claude.%s.stdout", skill), raw)
}

// ClaudeEnvKeys returns the names of the environment variables fake-claude-env.sh saw.
func (f *FakeAgents) ClaudeEnvKeys() []string {
	return strings.Fields(string(f.read("claude.env")))
}

// SlowRuns counts the starts of fake-slow.sh and whether one of them ran to its end.
func (f *FakeAgents) SlowRuns() (int, bool) {
	runs := string(f.read("slow.runs"))
	return strings.Count(runs, "started"), strings.Contains(runs, "finished")
}

// HardLinkAnswers makes fake-codex-link.sh hard-link its answer file instead of a symlink.
func (f *FakeAgents) HardLinkAnswers() {
	f.write("codex.hardlink", []byte("1"))
}
