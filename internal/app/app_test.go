package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/internal/config"
)

func TestHandler(t *testing.T) {
	server := httptest.NewServer(app.Handler("sha-abc1234"))
	defer server.Close()

	cases := map[string]struct {
		path     string
		wantCode int
		wantBody string
	}{
		"version names the build": {path: "/version", wantCode: http.StatusOK, wantBody: "jobseeker sha-abc1234\n"},
		"health answers ok":       {path: "/healthz", wantCode: http.StatusOK, wantBody: "ok\n"},
		"unknown path":            {path: "/nope", wantCode: http.StatusNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp, err := http.Get(server.URL + tc.path)
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			assert.Equal(t, tc.wantCode, resp.StatusCode)
			if tc.wantBody != "" {
				assert.Equal(t, tc.wantBody, string(body))
			}
		})
	}
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- app.Serve(ctx, config.Serve{HTTPAddr: "127.0.0.1:0"}, "dev")
	}()
	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop after the context ended")
	}
}

func TestServeFailsOnABusyAddress(t *testing.T) {
	busy := httptest.NewServer(http.NotFoundHandler())
	defer busy.Close()

	err := app.Serve(context.Background(), config.Serve{HTTPAddr: busy.Listener.Addr().String()}, "dev")

	assert.ErrorContains(t, err, "cannot listen on")
}
