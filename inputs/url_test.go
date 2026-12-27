package inputs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

func TestURLInputParseJSON(t *testing.T) {
	wantExpiry := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		body       string
		jsonKey    string
		expiryKey  string
		wantTitle  string
		wantExpiry *time.Time
		wantOK     bool
	}{
		{name: "nested title and expiry", body: `{"now":{"title":" Song\n","expiry":"2026-09-11T12:00:00Z"}}`, jsonKey: "now.title", expiryKey: "now.expiry", wantTitle: "Song", wantExpiry: &wantExpiry, wantOK: true},
		{name: "number and invalid expiry", body: `{"title":1000000,"expiry":"later"}`, jsonKey: "title", expiryKey: "expiry", wantTitle: "1000000", wantOK: true},
		{name: "missing title", body: `{}`, jsonKey: "title"},
		{name: "no JSON", body: `Song`, jsonKey: "title"},
		{name: "null title", body: `{"title":null}`, jsonKey: "title", wantOK: true},
		{name: "object as title", body: `{"title":{"text":"Song"}}`, jsonKey: "title"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := &URLInput{
				InputBase: core.NewInputBase("test"),
				settings:  config.URLInputConfig{JSONKey: tt.jsonKey, ExpiryKey: tt.expiryKey},
			}
			title, expiresAt, ok := input.parseJSON([]byte(tt.body))
			if title != tt.wantTitle || ok != tt.wantOK {
				t.Fatalf("parseJSON() = (%q, %v, %v), want title %q and ok %v", title, expiresAt, ok, tt.wantTitle, tt.wantOK)
			}
			if tt.wantExpiry == nil {
				if expiresAt != nil {
					t.Fatalf("expiresAt = %v, want nil", expiresAt)
				}
			} else if expiresAt == nil || !expiresAt.Equal(*tt.wantExpiry) {
				t.Fatalf("expiresAt = %v, want %v", expiresAt, tt.wantExpiry)
			}
		})
	}
}

func TestURLInputPollRejectsUnsuccessfulStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)

	input, err := NewURLInput("test", &config.URLInputConfig{URL: server.URL, PollingInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	input.poll(context.Background())
	if input.GetMetadata() != nil {
		t.Fatal("unsuccessful response replaced metadata")
	}
}

func TestURLInputPollBodyLimit(t *testing.T) {
	for size, want := range map[int]string{maxBodyBytes: "Song", maxBodyBytes + 1: "previous"} {
		// The handler only ends an oversized response once the client hangs up,
		// so reading past the limit runs into the deadline below.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("Song" + strings.Repeat("\n", size-len("Song"))))
			if size > maxBodyBytes {
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}
		}))
		t.Cleanup(server.Close)

		input, err := NewURLInput("test", &config.URLInputConfig{URL: server.URL, PollingInterval: 1})
		if err != nil {
			t.Fatal(err)
		}
		input.SetMetadata(&core.Metadata{Title: "previous"})

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		input.poll(ctx)
		if ctx.Err() != nil {
			t.Errorf("%d-byte response was read past the limit", size)
		}
		cancel()
		if title := input.GetMetadata().Title; title != want {
			t.Errorf("%d-byte response: title of %d bytes, want %q", size, len(title), want)
		}
	}
}

func TestURLInputStartCancelsActiveRequest(t *testing.T) {
	requestStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(requestStarted)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	input, err := NewURLInput("test", &config.URLInputConfig{URL: server.URL, PollingInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- input.Start(ctx)
	}()

	select {
	case <-requestStarted:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start() did not stop after cancellation")
	}
}

func TestURLInputStartPollTimes(t *testing.T) {
	// A feed returns its last entry that is published by the time of the poll. All times
	// are in seconds after the start.
	type entry struct {
		published float64
		title     string
		expires   int64 // 0 means no expiry
		down      bool
	}
	// Long enough to overflow a wait that keeps doubling.
	stuck := []float64{0, 5, 7, 10, 15, 24, 41, 74}
	for at := 134.0; at < 2400; at += 60 {
		stuck = append(stuck, at)
	}
	tests := []struct {
		name     string
		interval int
		feed     []entry
		want     []float64
	}{
		{
			name: "song on time, late song, then a failed poll at the expiry", interval: 30,
			feed: []entry{
				{title: "A", expires: 10}, {published: 10, title: "B", expires: 40},
				{published: 43, title: "C", expires: 100},
				{published: 100, down: true}, {published: 101, title: "D"},
			},
			want: []float64{0, 10, 40, 42, 45, 75, 100, 102},
		},
		{
			name: "feed keeps the expired song", interval: 60,
			feed: []entry{{title: "A", expires: 5}},
			want: stuck,
		},
		{
			name: "failed first poll", interval: 30,
			feed: []entry{{down: true}, {published: 3, title: "A"}},
			want: []float64{0, 2, 5, 35},
		},
		{
			name: "no expiry, failed poll at 60 and blank title at 90", interval: 30,
			feed: []entry{{title: "A"}, {published: 60, down: true}, {published: 90}, {published: 96, title: "B"}},
			want: []float64{0, 30, 60, 90, 92, 95, 100},
		},
		{
			name: "expiry in the year 9922, too far away for a time.Duration", interval: 30,
			feed: []entry{{title: "A", expires: 250_000_000_000}},
			want: []float64{0, 30, 60},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				var polls []float64
				server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					now := time.Since(start).Seconds()
					polls = append(polls, now)
					// Slow enough to tell the start of a poll from its end. It also lets virtual
					// time move, so a loop that polls nonstop fails the test instead of hanging it.
					time.Sleep(time.Second)
					var current entry
					for _, e := range tt.feed {
						if e.published <= now {
							current = e
						}
					}
					if current.down {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					expiry := ""
					if current.expires > 0 {
						expiry = time.Unix(start.Unix()+current.expires, 0).Format(time.RFC3339)
					}
					_, _ = fmt.Fprintf(w, `{"title":%q,"expiry":%q}`, current.title, expiry)
				}))
				transport := http.DefaultTransport
				t.Cleanup(func() { http.DefaultTransport = transport })
				http.DefaultTransport = server.Client().Transport

				input, err := NewURLInput("test", &config.URLInputConfig{
					URL: server.URL, PollingInterval: tt.interval,
					JSONParsing: true, JSONKey: "title", ExpiryKey: "expiry",
				})
				if err != nil {
					t.Fatal(err)
				}
				untilNext := time.Duration(int(tt.want[len(tt.want)-1])+tt.interval) * time.Second
				ctx, cancel := context.WithTimeout(t.Context(), untilNext-time.Millisecond)
				defer cancel()
				if err := input.Start(ctx); err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(polls, tt.want) {
					t.Errorf("polls at %v, want %v", polls, tt.want)
				}
			})
		})
	}
}
