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
	"strings"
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

func TestDashboardEscapesStationName(t *testing.T) {
	page := dashboardHTML(`"Zuid" <West>`, "", "", "")
	if strings.Contains(page, `"Zuid"`) || strings.Contains(page, "<West>") || !strings.Contains(page, "&#34;Zuid&#34; &lt;West&gt;") {
		t.Error("the station name is not escaped")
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

		n, err := client.Read(frame)
		if err != nil {
			t.Fatalf("read next message: %v", err)
		}
		// The page may miss one heartbeat without dropping the connection.
		if idle := time.Since(start); idle >= silenceTimeout/2 || !bytes.Contains(frame[:n], []byte(`{"type":"heartbeat"}`)) {
			t.Fatalf("message after %v = %q, want a heartbeat in less than %v", idle, frame[:n], silenceTimeout/2)
		}
	})
}

func TestServeAssetSendsOnlyChangedContent(t *testing.T) {
	get := func(content, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.Header.Set("If-None-Match", etag)
		rec := httptest.NewRecorder()
		serveAsset(asset{data: []byte(content)})(rec, req)
		return rec
	}

	etag := get("old", "").Header().Get("ETag")
	if code := get("old", etag).Code; code != http.StatusNotModified {
		t.Errorf("status for a current copy = %d, want %d", code, http.StatusNotModified)
	}
	if rec := get("new", etag); rec.Code != http.StatusOK || rec.Body.String() != "new" {
		t.Errorf("response for an outdated copy = %d %q, want %d %q", rec.Code, rec.Body, http.StatusOK, "new")
	}
}
