package web

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"testing/synctest"
	"time"

	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

func TestServerStartReturnsBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", ":0") //nolint:gosec // Test-only listener reserves a wildcard port and serves no data.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	server := &Server{
		port:         listener.Addr().(*net.TCPAddr).Port,
		router:       core.NewMetadataRouter(),
		dashboardHub: utils.NewWebSocketHub("test"),
	}
	err = server.Start(context.Background())
	if _, ok := errors.AsType[*net.OpError](err); !ok {
		t.Fatalf("Start() error = %v, want bind failure", err)
	}
}

// pipeResponse hands one end of a pipe to the handler as its connection.
type pipeResponse struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (p pipeResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return p.conn, bufio.NewReadWriter(bufio.NewReader(p.conn), bufio.NewWriter(p.conn)), nil
}

func TestIdleDashboardGetsHeartbeatWellWithinSilenceTimeout(t *testing.T) {
	match := regexp.MustCompile(`silenceTimeout = (\d+);`).FindStringSubmatch(jsContent)
	if match == nil {
		t.Fatal("dashboard.js has no silenceTimeout")
	}
	silenceTimeout, err := time.ParseDuration(match[1] + "ms")
	if err != nil {
		t.Fatal(err)
	}

	server, err := NewServer(0, core.NewMetadataRouter(), "Test FM", "#e6007e")
	if err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		conn, client := net.Pipe()
		defer client.Close() //nolint:errcheck // Best-effort cleanup

		r := httptest.NewRequest(http.MethodGet, "/ws/dashboard", http.NoBody)
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Sec-WebSocket-Version", "13")
		r.Header.Set("Sec-WebSocket-Key", "AAAAAAAAAAAAAAAAAAAAAA==")
		go server.dashboardHub.HandleConnection(pipeResponse{httptest.NewRecorder(), conn}, r)

		frame := make([]byte, 1024)
		if _, err := client.Read(frame); err != nil {
			t.Fatalf("read initial state: %v", err)
		}
		start := time.Now()

		// The page may miss one heartbeat without dropping the connection.
		if err := client.SetReadDeadline(start.Add(silenceTimeout / 2)); err != nil {
			t.Fatal(err)
		}
		n, err := client.Read(frame)
		if err != nil {
			t.Fatalf("no message within %v: %v", silenceTimeout/2, err)
		}
		if !bytes.Contains(frame[:n], []byte(`{"type":"heartbeat"}`)) {
			t.Fatalf("message after %v = %q, want a heartbeat", time.Since(start), frame[:n])
		}
	})
}
