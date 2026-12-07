package tests

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	Claude = "claude"
	Codex  = "codex"

	ScreenJobs    = "screen-jobs"
	PickJobs      = "pick-jobs"
	UpdateProfile = "update-profile"
)

// FakeAgents drives testdata/fake-*.sh through files in Home, the agent home the bot sets as HOME.
type FakeAgents struct {
	Home      string
	Dir       string
	ClaudeBin string
	CodexBin  string

	t *testing.T
}

func NewFakeAgents(t *testing.T) *FakeAgents {
	t.Helper()

	bin := t.TempDir()
	return &FakeAgents{
		Home:      t.TempDir(),
		Dir:       t.TempDir(),
		ClaudeBin: installScript(t, bin, "fake-claude.sh"),
		CodexBin:  installScript(t, bin, "fake-codex.sh"),
		t:         t,
	}
}

// installScript copies the script of this folder's testdata with the executable bit, which a patch of the tree may not keep.
func installScript(t *testing.T, dir, name string) string {
	t.Helper()

	_, source, _, ok := runtime.Caller(0)
	require.True(t, ok)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(source), "testdata", name))
	require.NoError(t, err)
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, raw, 0o755))
	return path
}

func (f *FakeAgents) Answer(backend, skill string, obj any) {
	f.t.Helper()

	if backend == Codex {
		out, err := json.Marshal(obj)
		require.NoError(f.t, err)
		f.write(fmt.Sprintf("codex.%s.output", skill), out)
		return
	}
	out, err := json.Marshal(map[string]any{
		"type":              "result",
		"subtype":           "success",
		"is_error":          false,
		"result":            "",
		"structured_output": obj,
	})
	require.NoError(f.t, err)
	f.write(fmt.Sprintf("claude.%s.stdout", skill), out)
}

// AnswerAll gives every backend the same answer for the skill.
func (f *FakeAgents) AnswerAll(skill string, obj any) {
	f.Answer(Claude, skill, obj)
	f.Answer(Codex, skill, obj)
}

func (f *FakeAgents) Fail(backend string) {
	f.write(fmt.Sprintf("%s.exit", backend), []byte("1"))
}

// Runs counts the runs of the skill on the backend.
func (f *FakeAgents) Runs(backend, skill string) int {
	n := 0
	for line := range strings.Lines(string(f.read(fmt.Sprintf("%s.runs", backend)))) {
		if strings.TrimSpace(line) == skill {
			n++
		}
	}
	return n
}

// ClearRuns forgets the runs and inputs seen so far.
func (f *FakeAgents) ClearRuns() {
	f.t.Helper()

	for _, backend := range []string{Claude, Codex} {
		f.remove(fmt.Sprintf("%s.runs", backend))
		for _, skill := range []string{ScreenJobs, PickJobs, UpdateProfile} {
			f.remove(fmt.Sprintf("%s.%s.input", backend, skill))
		}
	}
}

// Input decodes the input of the latest run of the skill on the backend; no run leaves out zero.
func (f *FakeAgents) Input(backend, skill string, out any) {
	f.t.Helper()

	raw := f.read(fmt.Sprintf("%s.%s.input", backend, skill))
	if len(raw) == 0 {
		return
	}
	require.NoError(f.t, json.Unmarshal(raw, out))
}

func (f *FakeAgents) write(name string, content []byte) {
	f.t.Helper()

	require.NoError(f.t, os.WriteFile(filepath.Join(f.Home, name), content, 0o600))
}

func (f *FakeAgents) remove(name string) {
	f.t.Helper()

	err := os.Remove(filepath.Join(f.Home, name))
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	require.NoError(f.t, err)
}

// read returns nothing for a file the program never wrote.
func (f *FakeAgents) read(name string) []byte {
	f.t.Helper()

	raw, err := os.ReadFile(filepath.Join(f.Home, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(f.t, err)
	return raw
}
