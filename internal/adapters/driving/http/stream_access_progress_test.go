package httpapi

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
)

// A direct-play viewer counts as playing while the bytes of its request keep
// leaving, and stops counting once its player stops reading, even though the
// request stays open. A paused TV left exactly such a request open for a whole
// night, and counting the open request held every background worker off until
// the server restarted.
func TestServeFileLogged_CountsTheViewerWhileBytesLeaveNotWhileTheRequestIsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "film.mkv")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, f.Truncate(1<<30))
	require.NoError(t, f.Close())

	const ttl = 1500 * time.Millisecond
	act := apptranscoding.NewPlaybackActivity(ttl)
	var returned atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer returned.Store(true)
		act.Touch("m")
		serveFileLogged(w, r, "m", path, func() { act.Touch("m") })
	}))
	defer srv.Close()

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()
	_, err = fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: x\r\nRange: bytes=1000-\r\n\r\n")
	require.NoError(t, err)
	br := bufio.NewReader(conn)
	buf := make([]byte, 64<<10)

	// Playing: the player keeps reading, at a few MB/s, for twice the TTL.
	deadline := time.Now().Add(2 * ttl)
	for time.Now().Before(deadline) {
		_, err := br.Read(buf)
		require.NoError(t, err)
		time.Sleep(5 * time.Millisecond)
	}
	assert.Equal(t, 1, act.ActiveSessionCount(), "a viewer whose bytes keep leaving must count, past the TTL")

	// Paused: the player stops reading and keeps the connection.
	time.Sleep(ttl + 2*directPlayProgressEvery)
	require.False(t, returned.Load(), "the stalled request is still open, as in prod")
	assert.Equal(t, 0, act.ActiveSessionCount(), "a request that stopped moving bytes must stop counting")
}
