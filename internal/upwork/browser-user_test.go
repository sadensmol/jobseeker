package upwork

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/user"
	"strings"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	qaProfileDir = "/tmp/jobseeker-chrome-qa"
	qaUID        = 999
	qaGID        = 998
)

type chownCall struct {
	name     string
	uid, gid int
}

// fakeOS records the system calls of the browser-user setup.
type fakeOS struct {
	euid      int
	user      *user.User
	lookupErr error
	mkdirErr  error
	chownErr  error
	removeErr error
	lookups   []string
	mkdirs    []string
	chowns    []chownCall
	removed   []string
}

func (f *fakeOS) sys() browserOS {
	return browserOS{
		geteuid: func() int { return f.euid },
		lookupUser: func(name string) (*user.User, error) {
			f.lookups = append(f.lookups, name)
			return f.user, f.lookupErr
		},
		mkdirTemp: func(dir, pattern string) (string, error) {
			f.mkdirs = append(f.mkdirs, pattern)
			if f.mkdirErr != nil {
				return "", f.mkdirErr
			}
			return qaProfileDir, nil
		},
		chown: func(name string, uid, gid int) error {
			f.chowns = append(f.chowns, chownCall{name: name, uid: uid, gid: gid})
			return f.chownErr
		},
		removeAll: func(path string) error {
			f.removed = append(f.removed, path)
			return f.removeErr
		},
	}
}

func browserAccount() *user.User {
	return &user.User{Username: "browser", Uid: "999", Gid: "998", HomeDir: "/home/browser"}
}

func warnLines(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &line), raw)
		if line["level"] == "warn" {
			out = append(out, line)
		}
	}
	return out
}

func TestChromeOptionsAsNonRootKeepsSandboxWithoutBrowserUser(t *testing.T) {
	t.Parallel()
	fake := &fakeOS{euid: 1000, user: browserAccount()}

	opts, removeProfile := chromeOptions(context.Background(), "", fake.sys())
	withPath, _ := chromeOptions(context.Background(), "/headless-shell/headless-shell", fake.sys())
	removeProfile()

	assert.Len(t, opts, 1)
	assert.Len(t, withPath, 2)
	assert.Empty(t, fake.lookups)
	assert.Empty(t, fake.mkdirs)
	assert.Empty(t, fake.removed)
}

func TestChromeOptionsAsRootRunsChromeAsBrowserUser(t *testing.T) {
	t.Parallel()
	fake := &fakeOS{euid: 0, user: browserAccount()}

	opts, removeProfile := chromeOptions(context.Background(), "/headless-shell/headless-shell", fake.sys())

	assert.Len(t, opts, 2+4)
	assert.Equal(t, []string{"browser"}, fake.lookups)
	assert.Equal(t, []chownCall{{name: qaProfileDir, uid: qaUID, gid: qaGID}}, fake.chowns)
	assert.Empty(t, fake.removed)
	removeProfile()
	assert.Equal(t, []string{qaProfileDir}, fake.removed)
}

func TestChromeOptionsAsRootWithoutBrowserUserWarnsAndKeepsSandbox(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	ctx := zerolog.New(&logs).WithContext(context.Background())
	fake := &fakeOS{euid: 0, lookupErr: user.UnknownUserError("browser")}

	opts, removeProfile := chromeOptions(ctx, "", fake.sys())
	removeProfile()

	assert.Len(t, opts, 1)
	assert.Empty(t, fake.mkdirs)
	assert.Empty(t, fake.removed)
	warn := warnLines(t, &logs)
	require.Len(t, warn, 1)
	assert.Contains(t, warn[0]["message"], "browser")
	assert.Contains(t, warn[0]["error"], "unknown user browser")
}

func TestPrepareBrowserUserGivesProfileFolderToBrowserUser(t *testing.T) {
	t.Parallel()
	fake := &fakeOS{user: browserAccount()}

	process, _, err := prepareBrowserUser(fake.sys())

	require.NoError(t, err)
	assert.Equal(t, browserProcess{
		profileDir: qaProfileDir,
		env:        []string{"HOME=/home/browser", "PATH=/usr/local/bin:/usr/bin:/bin"},
		credential: &syscall.Credential{Uid: qaUID, Gid: qaGID},
	}, process)
	assert.Equal(t, []string{"jobseeker-chrome-"}, fake.mkdirs)
	assert.Equal(t, []chownCall{{name: qaProfileDir, uid: qaUID, gid: qaGID}}, fake.chowns)
	assert.Len(t, process.options(), 4)
}

func TestPrepareBrowserUserRefusesNonNumericIDs(t *testing.T) {
	t.Parallel()
	for name, account := range map[string]*user.User{
		"uid": {Username: "browser", Uid: "S-1-5-21", Gid: "998", HomeDir: "/home/browser"},
		"gid": {Username: "browser", Uid: "999", Gid: "", HomeDir: "/home/browser"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeOS{user: account}

			_, _, err := prepareBrowserUser(fake.sys())

			require.Error(t, err)
			assert.Contains(t, err.Error(), name)
			assert.Empty(t, fake.mkdirs)
			assert.Empty(t, fake.chowns)
		})
	}
}

func TestPrepareBrowserUserReturnsLookupError(t *testing.T) {
	t.Parallel()
	fake := &fakeOS{lookupErr: user.UnknownUserError("browser")}

	_, _, err := prepareBrowserUser(fake.sys())

	var unknown user.UnknownUserError
	assert.ErrorAs(t, err, &unknown)
	assert.Empty(t, fake.mkdirs)
}

func TestPrepareBrowserUserReturnsFolderError(t *testing.T) {
	t.Parallel()
	mkdirErr := errors.New("no space left on device")
	fake := &fakeOS{user: browserAccount(), mkdirErr: mkdirErr}

	_, _, err := prepareBrowserUser(fake.sys())

	assert.ErrorIs(t, err, mkdirErr)
	assert.Empty(t, fake.chowns)
	assert.Empty(t, fake.removed)
}

func TestPrepareBrowserUserRemovesFolderWhenChownFails(t *testing.T) {
	t.Parallel()
	chownErr := errors.New("operation not permitted")
	fake := &fakeOS{user: browserAccount(), chownErr: chownErr}

	_, _, err := prepareBrowserUser(fake.sys())

	assert.ErrorIs(t, err, chownErr)
	assert.Equal(t, []string{qaProfileDir}, fake.removed)
}

func TestPrepareBrowserUserLogsFailedFolderRemoval(t *testing.T) {
	var logs bytes.Buffer
	old := log.Logger
	log.Logger = zerolog.New(&logs)
	t.Cleanup(func() { log.Logger = old })
	fake := &fakeOS{user: browserAccount(), removeErr: errors.New("device busy")}

	_, removeProfile, err := prepareBrowserUser(fake.sys())
	require.NoError(t, err)
	removeProfile()

	warn := warnLines(t, &logs)
	require.Len(t, warn, 1)
	assert.Equal(t, "device busy", warn[0]["error"])
	assert.Contains(t, warn[0]["message"], qaProfileDir)
}
