package outputs

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

func TestIcecastOutputChecksResponseMessage(t *testing.T) {
	tests := []struct {
		message string
		wantErr bool
	}{
		{message: "Metadata update successful"},
		{message: "Mountpoint will not accept URL updates", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.message, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if song := r.URL.Query().Get("song"); song != "Artist - Title" {
					t.Errorf("song = %q, want %q", song, "Artist - Title")
				}
				_, _ = w.Write([]byte("<?xml version=\"1.0\"?>\n<iceresponse><message>" + tt.message + "</message><return>1</return></iceresponse>\n"))
			}))
			t.Cleanup(server.Close)
			if err := newTestIcecastOutput(server, false).sendToIcecast("Artist - Title"); (err != nil) != tt.wantErr {
				t.Fatalf("sendToIcecast() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestIcecastOutputTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	// The shared client does not trust the test certificate, so a certificate
	// error shows that the request was made over TLS.
	var certErr *tls.CertificateVerificationError
	if err := newTestIcecastOutput(server, true).sendToIcecast("Artist - Title"); !errors.As(err, &certErr) {
		t.Fatalf("sendToIcecast() error = %v, want a certificate verification error", err)
	}
}

func TestIcecastOutputDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("redirect was followed")
	}))
	t.Cleanup(target.Close)
	server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	t.Cleanup(server.Close)

	if err := newTestIcecastOutput(server, false).sendToIcecast("Artist - Title"); err == nil {
		t.Fatal("sendToIcecast() error = nil, want status error")
	}
}

func TestIcecastOutputSendsCurrentTitleAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		songs := make(chan string, 10)
		server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			song := r.URL.Query().Get("song")
			songs <- song
			if song == "Refused" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("Metadata update successful"))
		}))
		transport := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = transport })
		http.DefaultTransport = server.Client().Transport

		output := NewIcecastOutput("test", config.IcecastOutputConfig{Server: "icecast", Port: 8000})
		go func() { _ = output.Start(t.Context()) }()
		wantInNextMinute := func(want ...string) {
			t.Helper()
			synctest.Sleep(time.Minute)
			var got []string
			for len(songs) > 0 {
				got = append(got, <-songs)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("songs = %q, want %q", got, want)
			}
		}

		wantInNextMinute() // nothing to send yet

		if err := output.Send(&core.StructuredText{Title: "Song"}); err != nil {
			t.Fatal(err)
		}
		wantInNextMinute("Song", "Song")
		wantInNextMinute("Song")

		// Neither the failed title nor the one before it is sent again.
		if err := output.Send(&core.StructuredText{Title: "Refused"}); err == nil {
			t.Fatal("Send() error = nil, want a status error")
		}
		wantInNextMinute("Refused")
	})
}

func newTestIcecastOutput(server *httptest.Server, useTLS bool) *IcecastOutput {
	addr := server.Listener.Addr().(*net.TCPAddr)
	return NewIcecastOutput("test", config.IcecastOutputConfig{Server: addr.IP.String(), Port: addr.Port, Mountpoint: "/live", TLS: useTLS})
}
