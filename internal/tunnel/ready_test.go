package tunnel_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/tunnel"
)

const (
	readyPath     = "/upwork/login/ready"
	probeInterval = 10 * time.Millisecond
)

// origin answers 404 on readyPath for the first misses probes, then 200.
func origin(t *testing.T, misses int32) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != readyPath {
			http.NotFound(w, r)
			return
		}
		if probes.Add(1) <= misses {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, &probes
}

func TestReadyReturnsOnceThePathAnswers(t *testing.T) {
	srv, probes := origin(t, 0)

	err := tunnel.Ready(context.Background(), srv.URL, tunnel.ReadyData{Path: readyPath, Wait: time.Second, Interval: probeInterval})

	require.NoError(t, err)
	assert.Equal(t, int32(1), probes.Load())
}

func TestReadyWaitsWhileTheAddressDoesNotAnswerYet(t *testing.T) {
	srv, probes := origin(t, 2)

	err := tunnel.Ready(context.Background(), srv.URL, tunnel.ReadyData{Path: readyPath, Wait: time.Second, Interval: probeInterval})

	require.NoError(t, err)
	assert.Equal(t, int32(3), probes.Load())
}

func TestReadyFailsWhenTheAddressNeverAnswers(t *testing.T) {
	srv, _ := origin(t, 1<<30)

	err := tunnel.Ready(context.Background(), srv.URL, tunnel.ReadyData{Path: readyPath, Wait: 100 * time.Millisecond, Interval: probeInterval})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not answer in 100ms")
}

func TestReadyFailsWhenAResolverDoesNotKnowTheHost(t *testing.T) {
	srv, probes := origin(t, 0)
	address := strings.Replace(srv.URL, "127.0.0.1", "new-tunnel.invalid", 1)

	// nothing listens on port 1: the lookup fails, so the page is never asked
	err := tunnel.Ready(context.Background(), address, tunnel.ReadyData{
		Path: readyPath, Resolvers: []string{"127.0.0.1:1"}, Wait: 100 * time.Millisecond, Interval: probeInterval,
	})

	require.Error(t, err)
	assert.Zero(t, probes.Load())
}

func TestReadyStopsWhenTheContextEnds(t *testing.T) {
	srv, _ := origin(t, 1<<30)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := tunnel.Ready(ctx, srv.URL, tunnel.ReadyData{Path: readyPath, Wait: time.Minute, Interval: probeInterval})

	require.ErrorIs(t, err, context.Canceled)
}
