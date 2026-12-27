package outputs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

func TestNewWebSocketOutputRejectsNegativeHeartbeatInterval(t *testing.T) {
	_, err := NewWebSocketOutput("ws", config.WebSocketOutputConfig{Path: "/ws", HeartbeatInterval: -1})
	if err == nil || !strings.Contains(err.Error(), "heartbeatInterval") {
		t.Fatalf("NewWebSocketOutput() error = %v, want a heartbeatInterval error", err)
	}
}

func TestWebSocketOutputSendsMappedUpdatesAndUnmappedHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		output, err := NewWebSocketOutput("ws", config.WebSocketOutputConfig{
			Path:              "/ws",
			HeartbeatInterval: 1,
			PayloadMapping:    map[string]any{"event": "{{.type}} {{.title}}"},
		})
		if err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		output.RegisterRoutes(mux)
		client := httptest.NewTestServer(t, mux).Client()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		dial := func() *websocket.Conn {
			conn, _, err := websocket.Dial(ctx, "ws://example.com/ws", &websocket.DialOptions{HTTPClient: client}) //nolint:bodyclose // The library closes it
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.CloseNow() })
			return conn
		}
		expect := func(conn *websocket.Conn, want string) {
			t.Helper()
			msgType, msg, err := conn.Read(ctx)
			if err != nil || msgType != websocket.MessageText || string(msg) != want {
				t.Fatalf("message = %v %s, %v, want text %s", msgType, msg, err, want)
			}
		}

		start := time.Now()
		expect(dial(), `{"type":"heartbeat"}`)
		if got := time.Since(start); got != time.Second {
			t.Errorf("heartbeat after %v, want 1s", got)
		}

		_ = output.Send(&core.StructuredText{Title: "First"})
		conn := dial()
		expect(conn, `{"event":"metadata_update First"}`)
		_ = output.Send(&core.StructuredText{Title: "Second"})
		expect(conn, `{"event":"metadata_update Second"}`)
	})
}
