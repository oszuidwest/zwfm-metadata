package utils

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestDoOKLimitsErrorResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		if _, err := w.Write([]byte(strings.Repeat("x", maxBodyBytes*2))); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	err = DoOK(req)
	if err == nil {
		t.Fatal("DoOK() error = nil, want status error")
	}
	if !strings.Contains(err.Error(), "status 502") {
		t.Fatalf("DoOK() error = %q, want status 502", err)
	}
	if len(err.Error()) > maxBodyBytes+100 {
		t.Fatalf("DoOK() error length = %d, want bounded response body", len(err.Error()))
	}
}

func TestDoOKBodyReportsReadError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("short"))
	}))
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DoOKBody(req); err == nil {
		t.Fatal("DoOKBody() error = nil, want read error")
	}
}

func TestGetDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("redirect was followed")
	}))
	t.Cleanup(target.Close)
	feed := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	t.Cleanup(feed.Close)

	resp, err := Get(t.Context(), feed.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusFound)
	}
}

func TestGetReplacesDeadHTTP2Connection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := httptest.NewTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor != 2 {
				t.Errorf("protocol = %s, want HTTP/2", r.Proto)
			}
		}))
		server.EnableHTTP2 = true
		memory := server.Client().Transport.(*http.Transport)

		original := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = original })
		transport := original.(*http.Transport).Clone()
		t.Cleanup(transport.CloseIdleConnections)
		transport.Proxy = nil
		transport.TLSClientConfig = memory.TLSClientConfig
		var conn *lossyConn
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			dialed, err := memory.DialTLSContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			conn = &lossyConn{Conn: dialed.(*tls.Conn).NetConn()}
			return conn, nil
		}
		http.DefaultTransport = transport

		get := func() {
			t.Helper()
			resp, err := Get(t.Context(), "https://example.com")
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
		}
		get()
		conn.dropped.Store(true)
		synctest.Sleep(20 * time.Second) // a ping after 15 seconds, no answer within 5
		get()
	})
}

// lossyConn loses what is written to it once dropped is set, like a connection that a
// firewall has forgotten.
type lossyConn struct {
	net.Conn
	dropped atomic.Bool
}

func (c *lossyConn) Write(p []byte) (int, error) {
	if c.dropped.Load() {
		return len(p), nil
	}
	return c.Conn.Write(p)
}
