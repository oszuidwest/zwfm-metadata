package utils

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestWebSocketHubSendsMessagesInOrder(t *testing.T) {
	const broadcasts = 250 // fits in the send buffer, so the client is never too slow
	hub := NewWebSocketHub("test")
	hub.pingInterval = 5 * time.Millisecond
	var sends sync.WaitGroup
	hub.SetOnConnect(func() any {
		sends.Go(func() { hub.Broadcast(map[string]int{"id": 1}) })
		time.Sleep(50 * time.Millisecond) // gives the broadcast time to reach the lock
		return map[string]int{"id": 0}
	})
	conn := dialTestWebSocket(t, hub.HandleConnection, nil)
	waitForClientCount(t, hub, 1, time.Second)
	sends.Wait()

	sends.Go(func() {
		for i := 2; i <= broadcasts; i++ {
			hub.Broadcast(map[string]int{"id": i})
			if i%20 == 0 {
				time.Sleep(2 * time.Millisecond) // lets pings fall between the messages
			}
		}
	})
	defer sends.Wait()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for i := range broadcasts + 1 {
		if got := readMessage(t, ctx, conn)["id"]; got != float64(i) {
			t.Fatalf("message %d has id %v", i, got)
		}
	}
	if got := hub.ClientCount(); got != 1 {
		t.Fatalf("ClientCount() = %d, want 1", got)
	}
}

func TestWebSocketHubCloseDuringOnConnectRemovesClient(t *testing.T) {
	hub := NewWebSocketHub("test")
	handler, done := trackHandler(hub)
	client := make(chan *websocket.Conn, 1)
	hub.SetOnConnect(func() any {
		if err := (<-client).CloseNow(); err != nil {
			t.Errorf("CloseNow() error = %v", err)
		}
		return "old"
	})

	client <- dialTestWebSocket(t, handler, nil)
	waitForHandler(t, done, time.Second)
	waitForClientCount(t, hub, 0, time.Second)
}

func TestWebSocketHubSlowClientDisconnected(t *testing.T) {
	hub := NewWebSocketHub("test")
	hub.sendBufferSize = 2
	logs := captureLogs(t)
	handler, handlerDone := trackHandler(hub)

	dialTestWebSocket(t, handler, nil)

	waitForClientCount(t, hub, 1, time.Second)

	var hubConn *websocket.Conn
	hub.mu.RLock()
	for conn := range hub.clients {
		hubConn = conn
	}
	hub.mu.RUnlock()

	// An open message writer holds up writePump, so the small send buffer fills
	// up and Broadcast detects the slow client.
	writer, err := hubConn.Writer(t.Context(), websocket.MessageText)
	if err != nil {
		t.Fatalf("Writer() error = %v", err)
	}
	for i := range 100 {
		hub.Broadcast(map[string]any{"i": i})
	}

	// Writing works again well before the write timeout, so only the full buffer
	// can end the connection.
	writer.Close() //nolint:errcheck,gosec // writePump may have closed the connection already

	waitForHandler(t, handlerDone, 5*time.Second)
	waitForClientCount(t, hub, 0, 2*time.Second)

	if got := strings.Count(logs.String(), "too slow"); got != 1 {
		t.Fatalf("logged %d slow client warnings, want 1", got)
	}
	if !strings.Contains(logs.String(), "remote_addr=192.0.2.1:") {
		t.Fatalf("log = %s, want the client address", logs)
	}
}

func TestWebSocketHubClientInitiatedClose(t *testing.T) {
	hub := NewWebSocketHub("test")

	conn := dialTestWebSocket(t, hub.HandleConnection, nil)

	waitForClientCount(t, hub, 1, time.Second)

	// Client-initiated close: readPump detects the closed connection and
	// returns, which makes writePump exit via its deferred disconnectClient.
	conn.Close(websocket.StatusNormalClosure, "") //nolint:errcheck,gosec // Best-effort cleanup

	waitForClientCount(t, hub, 0, 2*time.Second)
}

func TestWebSocketHubBroadcastMarshalFailure(t *testing.T) {
	hub := NewWebSocketHub("test")

	conn := dialTestWebSocket(t, hub.HandleConnection, nil)

	waitForClientCount(t, hub, 1, time.Second)

	// Channels cannot be marshaled to JSON. The client must see nothing of the failure
	// and still receive the next message.
	hub.Broadcast(make(chan int))
	hub.Broadcast("next")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, msg, err := conn.Read(ctx); err != nil || string(msg) != `"next"` {
		t.Fatalf("Read() = %q, %v, want the next message", msg, err)
	}
}

func TestWebSocketHubOnConnectMarshalFailureRemovesClient(t *testing.T) {
	hub := NewWebSocketHub("test")

	hub.SetOnConnect(func() any {
		return make(chan int)
	})

	conn := dialTestWebSocket(t, hub.HandleConnection, nil)

	// The marshal failure in HandleConnection closes the connection
	// before registration, so the client never appears in the map.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("Read() error = %v, want a closed connection", err)
	}

	if got := hub.ClientCount(); got != 0 {
		t.Fatalf("ClientCount() = %d after onConnect marshal failure, want 0", got)
	}
}

func TestWebSocketHubSendsHeartbeatOnlyWhenIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hub := NewWebSocketHub("test")
		hub.SetHeartbeat(10*time.Second, []byte(`"heartbeat"`))

		conn := dialTestWebSocket(t, hub.HandleConnection, nil)

		// Each broadcast comes within the interval and starts it again.
		start := time.Now()
		for _, at := range []time.Duration{6 * time.Second, 12 * time.Second, 18 * time.Second} {
			time.AfterFunc(at, func() { hub.Broadcast("busy") })
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		for _, want := range []string{`"busy" 6s`, `"busy" 12s`, `"busy" 18s`, `"heartbeat" 28s`, `"heartbeat" 38s`} {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("Read() error = %v", err)
			}
			if got := fmt.Sprintf("%s %v", msg, time.Since(start)); got != want {
				t.Fatalf("message = %s, want %s", got, want)
			}
		}
	})
}

func TestWebSocketHubCountsDeadlineFromLastPong(t *testing.T) {
	const pong = "\x8a\x81\x00\x00\x00\x00" // its payload repeats the number of the ping
	// Announces 1 TiB and sends enough of it to fill the hub's read buffer, because the hub
	// notices nothing before that. The peer cannot answer a ping in the middle of a frame.
	endlessFrame := "\x82\xff\x00\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00" + strings.Repeat("x", 64<<10)

	tests := []struct {
		name   string
		frames map[time.Duration]string
		want   time.Duration
	}{
		{"no pong", nil, 60 * time.Second},
		{"pongs 29 and 58 seconds after the ping", map[time.Duration]string{59 * time.Second: pong + "1", 118 * time.Second: pong + "2"}, 178 * time.Second},
		{"unsolicited pong before the first ping", map[time.Duration]string{time.Second: pong + "1"}, 61 * time.Second},
		{"data of an endless frame", map[time.Duration]string{59 * time.Second: endlessFrame}, 60 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hub := NewWebSocketHub("test")
				server := httptest.NewTestServer(t, http.HandlerFunc(hub.HandleConnection))
				r := httptest.NewRequest(http.MethodGet, "http://example.com/", http.NoBody)
				r.RequestURI = ""
				r.Header.Set("Connection", "Upgrade")
				r.Header.Set("Upgrade", "websocket")
				r.Header.Set("Sec-WebSocket-Version", "13")
				r.Header.Set("Sec-WebSocket-Key", "AAAAAAAAAAAAAAAAAAAAAA==")
				resp, err := server.Client().Do(r)
				if err != nil {
					t.Fatalf("Do() error = %v", err)
				}
				defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup

				// The body of a 101 response is the raw connection.
				conn := resp.Body.(io.ReadWriter)
				start := time.Now()
				for at, data := range tt.frames {
					time.AfterFunc(at, func() {
						conn.Write([]byte(data)) //nolint:errcheck,gosec // The hub may have closed the connection
					})
				}

				io.Copy(io.Discard, conn) //nolint:errcheck,gosec // Ends when the hub closes the connection
				if got := time.Since(start); got != tt.want {
					t.Fatalf("dropped after %v, want %v", got, tt.want)
				}
			})
		})
	}
}

func TestWebSocketHubPendingPongDoesNotHoldUpMessages(t *testing.T) {
	hub := NewWebSocketHub("test")
	hub.pingInterval = 20 * time.Millisecond

	conn := dialTestWebSocket(t, hub.HandleConnection, &websocket.DialOptions{
		// The pong never comes, so the ping is still pending when the message is sent.
		OnPingReceived: func(context.Context, []byte) bool {
			hub.Broadcast(map[string]any{"kind": "broadcast"})
			return false
		},
	})

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	readMessage(t, ctx, conn)
}

func TestWebSocketHubDropsClientOnWriteTimeout(t *testing.T) {
	hub := NewWebSocketHub("test")
	hub.writeTimeout = 50 * time.Millisecond

	// The in-memory network has no buffer limit, so this needs a real socket.
	server := httptest.NewTestServer(t, http.HandlerFunc(hub.HandleConnection))
	server.Start()
	conn, _, err := websocket.Dial(t.Context(), server.URL, nil) //nolint:bodyclose // The library closes it
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer conn.CloseNow() //nolint:errcheck // Best-effort cleanup

	waitForClientCount(t, hub, 1, time.Second)

	// Too large for the socket buffers, so the write stalls on a client that does not read.
	hub.BroadcastMessage(make([]byte, 32<<20))
	waitForClientCount(t, hub, 0, 2*time.Second)
}

func TestWebSocketHubDiscardsClientMessages(t *testing.T) {
	hub := NewWebSocketHub("test")

	conn := dialTestWebSocket(t, hub.HandleConnection, nil)

	conn.CloseRead(t.Context())
	if err := conn.Write(t.Context(), websocket.MessageBinary, make([]byte, 1<<20)); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	// The pong proves that the hub has read past the message.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := conn.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
}

func TestWebSocketHubAcceptsAnyOrigin(t *testing.T) {
	hub := NewWebSocketHub("test")

	dialTestWebSocket(t, hub.HandleConnection, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://other.example"}},
	})
}

func TestWebSocketHubLimitsUpgradeErrorLog(t *testing.T) {
	hub := NewWebSocketHub("test")
	logs := captureLogs(t)

	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	r.Header.Set("Connection", strings.Repeat("x", 10000))
	hub.HandleConnection(httptest.NewRecorder(), r)

	if !strings.Contains(logs.String(), "Failed to upgrade") || logs.Len() > 1000 {
		t.Fatalf("log has %d bytes, want one short upgrade error", logs.Len())
	}
}

// captureLogs redirects the default logger to a buffer for the duration of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &logs
}

// dialTestWebSocket connects over an in-memory network, so it also works on a fake clock.
func dialTestWebSocket(t *testing.T, handler http.HandlerFunc, opts *websocket.DialOptions) *websocket.Conn {
	t.Helper()

	if opts == nil {
		opts = &websocket.DialOptions{}
	}
	server := httptest.NewTestServer(t, handler)
	opts.HTTPClient = server.Client()
	conn, _, err := websocket.Dial(t.Context(), server.URL, opts) //nolint:bodyclose // The library closes it
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	t.Cleanup(func() { conn.CloseNow() }) //nolint:errcheck,gosec // Best-effort cleanup

	return conn
}

// trackHandler returns the hub's handler and a channel that closes when the handler
// returns for its one connection, which it does once readPump has ended.
func trackHandler(hub *WebSocketHub) (handler http.HandlerFunc, returned <-chan struct{}) {
	done := make(chan struct{})

	return func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		hub.HandleConnection(w, r)
	}, done
}

func waitForHandler(t *testing.T, done <-chan struct{}, timeout time.Duration) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("timed out waiting for HandleConnection to return")
	}
}

func readMessage(t *testing.T, ctx context.Context, conn *websocket.Conn) map[string]any {
	t.Helper()
	var message map[string]any
	if err := wsjson.Read(ctx, conn, &message); err != nil {
		t.Fatal(err)
	}
	return message
}

func waitForClientCount(t *testing.T, hub *WebSocketHub, want int, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if got := hub.ClientCount(); got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for ClientCount() == %d, got %d", want, hub.ClientCount())
}
