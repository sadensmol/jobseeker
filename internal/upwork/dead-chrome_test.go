package upwork_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const deadBrowser = "#!/bin/sh\nexit 1\n"

func TestChromeThatDiesAtStartFailsEveryCallWithoutPanic(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(bin, []byte(deadBrowser), 0o755))
	browser, stop := upwork.NewChrome(context.Background(), bin)
	defer stop()

	for range 3 {
		_, err := browser.Open(context.Background(), "about:blank")

		assert.Error(t, err)
	}
	assert.Error(t, browser.SetCookies(context.Background(), []upwork.Cookie{{Name: "a", Value: "b", Domain: ".upwork.com", Path: "/"}}))
	_, err := browser.Cookies(context.Background())
	assert.Error(t, err)
}
