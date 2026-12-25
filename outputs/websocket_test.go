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
)

func TestNewWebSocketOutputRejectsNegativeHeartbeatInterval(t *testing.T) {
	_, err := NewWebSocketOutput("ws", config.WebSocketOutputConfig{Path: "/ws", HeartbeatInterval: -1})
	if err == nil || !strings.Contains(err.Error(), "heartbeatInterval") {
		t.Fatalf("NewWebSocketOutput() error = %v, want a heartbeatInterval error", err)
	}
}

func TestWebSocketOutputSendsUnmappedHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		output, err := NewWebSocketOutput("ws", config.WebSocketOutputConfig{
			Path:              "/ws",
			HeartbeatInterval: 30,
			PayloadMapping:    map[string]any{"event": "{{.type}}"},
		})
		if err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		output.RegisterRoutes(mux)
		client := httptest.NewTestServer(t, mux).Client()

		start := time.Now()
		conn, _, err := websocket.Dial(t.Context(), "ws://example.com/ws", &websocket.DialOptions{HTTPClient: client}) //nolint:bodyclose // The library closes it
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseNow() //nolint:errcheck // Best-effort cleanup

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		msgType, msg, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if msgType != websocket.MessageText {
			t.Errorf("message type = %v, want text", msgType)
		}
		if got := string(msg); got != `{"type":"heartbeat"}` {
			t.Errorf("message = %s, want {\"type\":\"heartbeat\"}", got)
		}
		if got := time.Since(start); got != 30*time.Second {
			t.Errorf("heartbeat after %v, want 30s", got)
		}
	})
}
