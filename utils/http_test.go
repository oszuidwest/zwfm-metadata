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
	body := strings.Repeat("x", maxBodyBytes)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(body + "extra"))
	}))
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if err := DoOK(req); err == nil || err.Error() != "status 400: "+body {
		t.Fatalf("DoOK() error = %v, want status 400 and the first %d bytes of the body", err, maxBodyBytes)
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

func TestErrorsLeaveOutURL(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, requestErr := Get(ctx, "https://example.com?key=secret") //nolint:bodyclose // There is no response.
	for name, err := range map[string]error{
		"failed request": requestErr,
		"invalid URL":    ValidateHTTPURL("https://example.com/%zz?key=secret"),
		"other scheme":   ValidateHTTPURL("ftp://example.com?key=secret"),
		"no host":        ValidateHTTPURL("https:/now?key=secret"),
	} {
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: error = %v, want an error without the URL", name, err)
		}
	}
}

func TestGetReplacesDeadHTTP2Connection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := httptest.NewTestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if r.ProtoMajor != 2 || r.UserAgent() != UserAgent() {
				t.Errorf("request = %s from %q, want HTTP/2 from %q", r.Proto, r.UserAgent(), UserAgent())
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
