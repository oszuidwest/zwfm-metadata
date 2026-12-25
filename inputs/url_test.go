package inputs

import (
	"context"
	"errors"
	"fmt"
	"io"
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
		{name: "nested title and expiry", body: `{"now":{"title":"Song","expiry":"2026-09-11T12:00:00Z"}}`, jsonKey: "now.title", expiryKey: "now.expiry", wantTitle: "Song", wantExpiry: &wantExpiry, wantOK: true},
		{name: "invalid expiry", body: `{"title":"Song","expiry":"later"}`, jsonKey: "title", expiryKey: "expiry", wantTitle: "Song", wantOK: true},
		{name: "missing title", body: `{}`, jsonKey: "title"},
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
	for _, size := range []int{maxBodyBytes, maxBodyBytes + 1} {
		// The handler only ends an oversized response once the client hangs up,
		// so reading past the limit runs into the deadline below.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", size)))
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
		if accepted := input.GetMetadata().Title != "previous"; accepted != (size <= maxBodyBytes) {
			t.Errorf("%d-byte response accepted = %v", size, accepted)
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// feedEntry is what a feed returns from the moment it is published, in seconds after
// the start.
type feedEntry struct {
	published int
	title     string
	expires   int // 0 means no expiry
	farExpiry bool
	down      bool
}

// pollTimes runs a URL input in virtual time and returns when it polled the feed, in
// seconds after the start.
func pollTimes(t *testing.T, interval int, feed []feedEntry, runFor time.Duration) []int {
	t.Helper()
	var polls []int
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		transport := http.DefaultTransport
		t.Cleanup(func() { http.DefaultTransport = transport })
		http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			now := int(time.Since(start).Seconds())
			polls = append(polls, now)
			// Virtual time only moves while everything waits, so without this a loop that
			// polls nonstop would hang the test instead of failing it.
			time.Sleep(time.Millisecond)
			var current feedEntry
			for _, entry := range feed {
				if entry.published <= now {
					current = entry
				}
			}
			if current.down {
				return nil, errors.New("connection refused")
			}
			expiry := ""
			if current.expires > 0 {
				expiry = start.Add(time.Duration(current.expires) * time.Second).Format(time.RFC3339)
			}
			if current.farExpiry {
				expiry = "9999-12-31T23:59:59Z"
			}
			body := fmt.Sprintf(`{"title":%q,"expiry":%q}`, current.title, expiry)
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})

		input, err := NewURLInput("test", &config.URLInputConfig{
			URL: "http://feed.test", PollingInterval: interval,
			JSONParsing: true, JSONKey: "title", ExpiryKey: "expiry",
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), runFor)
		defer cancel()
		if err := input.Start(ctx); err != nil {
			t.Fatal(err)
		}
	})
	return polls
}

func TestURLInputStartPollTimes(t *testing.T) {
	tests := []struct {
		name     string
		interval int
		feed     []feedEntry
		want     []int
	}{
		{
			name:     "next song on time",
			interval: 30,
			feed:     []feedEntry{{title: "A", expires: 40}, {published: 40, title: "B", expires: 200}},
			want:     []int{0, 30, 40, 60, 90, 120},
		},
		{
			name:     "every late song gets the short waits",
			interval: 30,
			feed: []feedEntry{
				{title: "A", expires: 40}, {published: 42, title: "B", expires: 100}, {published: 101, title: "C"},
			},
			want: []int{0, 30, 40, 41, 43, 60, 90, 100, 101, 120},
		},
		{
			name:     "waits stay below the interval",
			interval: 60,
			feed:     []feedEntry{{title: "A", expires: 1}},
			want:     []int{0, 1, 2, 4, 8, 16, 32, 60, 120},
		},
		{
			name:     "failed poll at the expiry",
			interval: 30,
			feed:     []feedEntry{{title: "A", expires: 40}, {published: 40, down: true}, {published: 41, title: "B"}},
			want:     []int{0, 30, 40, 41, 60, 90, 120},
		},
		{
			name:     "failed first poll",
			interval: 30,
			feed:     []feedEntry{{down: true}, {published: 2, title: "A"}},
			want:     []int{0, 1, 3, 30, 60, 90, 120},
		},
		{
			name:     "blank title without expiry",
			interval: 60,
			feed:     []feedEntry{{title: "A"}, {published: 60}, {published: 65, title: "B"}},
			want:     []int{0, 60, 61, 63, 67, 120},
		},
		{
			name:     "expiry too far away for a duration",
			interval: 30,
			feed:     []feedEntry{{title: "A", farExpiry: true}},
			want:     []int{0, 30, 60, 90, 120},
		},
		{
			name:     "expiry at a regular poll",
			interval: 30,
			feed:     []feedEntry{{title: "A", expires: 60}, {published: 61, title: "B"}},
			want:     []int{0, 30, 60, 61, 90, 120},
		},
		{
			name:     "failed poll with a current song",
			interval: 30,
			feed:     []feedEntry{{title: "A"}, {published: 31, down: true}},
			want:     []int{0, 30, 60, 90, 120},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pollTimes(t, tt.interval, tt.feed, 121*time.Second); !slices.Equal(got, tt.want) {
				t.Errorf("%d polls at %v, want %v", len(got), got[:min(len(got), 20)], tt.want)
			}
		})
	}
}

func TestURLInputStartStopsShortWaitsForStuckFeed(t *testing.T) {
	polls := pollTimes(t, 30, []feedEntry{{title: "A", expires: 1}}, 8*time.Hour-time.Second)

	// 960 regular polls, the one at the expiry, and 4 short waits before the next regular poll.
	if len(polls) != 965 {
		t.Errorf("polled %d times in 8 hours, want 965", len(polls))
	}
}
