package outputs

import (
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

const stereoToolStored = `{ "9985": { "enabled": "1", "active": "1", "value_text": "x", "value": "x", "type": "string", "text": "RadioText"} }`

func stereoToolRequests(t *testing.T, capture func(*http.Request) string, texts ...*core.StructuredText) []string {
	t.Helper()
	var mu sync.Mutex
	var got []string
	output := newTestStereoToolOutput(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, capture(r))
		_, _ = w.Write([]byte(stereoToolStored))
	})
	for _, st := range texts {
		if err := output.Send(st); err != nil {
			t.Fatalf("Send() error = %v", err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return slices.Sorted(slices.Values(got))
}

func TestStereoToolOutput_FieldIDs(t *testing.T) {
	st := &core.StructuredText{Artist: "Artist", Separator: "/", Title: "Title & More + 100%?"}
	next := &core.StructuredText{Title: "Ke$ha Café Ж"}
	got := stereoToolRequests(t, func(r *http.Request) string { return r.RequestURI }, st, next)

	// Pins the wire contract: Input character encoding, Streaming Output Song and FM RDS
	// Radio Text, each as {"<id>":{"forced":"1","new_value":...}} percent-encoded with
	// spaces as %20. Only RadioText escapes the "/", as %5C%2F.
	requestURI := func(id, value string) string {
		return "/json-1/lis%7B%22" + id + "%22%3A%7B%22forced%22%3A%221%22%2C%22new_value%22%3A%22" + value + "%22%7D%7D"
	}
	want := []string{
		requestURI("544", "2"), requestURI("544", "2"),
		requestURI("6751", "Artist%2FTitle%20%26%20More%20%2B%20100%25%3F"),
		requestURI("6751", "Ke%24ha%20Caf%C3%A9%20%D0%96"),
		requestURI("9985", "Artist%5C%2FTitle%20%26%20More%20%2B%20100%25%3F"),
		requestURI("9985", "Ke%ABha%20Caf%82%20"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("request URIs = %q, want %q", got, want)
	}
}

func TestStereoToolOutput_SendsValuesLiterally(t *testing.T) {
	tests := []struct {
		metadata string
		wantSong string
		wantRT   string
	}{
		{metadata: `A/B: <C> D|E\F`, wantSong: `"A/B: <C> D|E\F"`, wantRT: `"A\/B\: \<C\> D\|E\\F"`},
		{metadata: `Say "Hello"`, wantSong: `'Say "Hello"'`, wantRT: `'Say "Hello"'`},
		{metadata: `Don't "Stop"`, wantSong: `"Don't 'Stop'"`, wantRT: `"Don't 'Stop'"`},
	}
	for _, tt := range tests {
		t.Run(tt.metadata, func(t *testing.T) {
			st := &core.StructuredText{Title: tt.metadata}
			got := stereoToolRequests(t, func(r *http.Request) string { return r.URL.Path }, st)
			want := []string{
				`/json-1/lis{"544":{"forced":"1","new_value":"2"}}`,
				`/json-1/lis{"6751":{"forced":"1","new_value":` + tt.wantSong + `}}`,
				`/json-1/lis{"9985":{"forced":"1","new_value":` + tt.wantRT + `}}`,
			}
			if !slices.Equal(got, want) {
				t.Errorf("paths = %q, want %q", got, want)
			}
		})
	}
}

func TestStereoToolOutput_ReturnsFieldErrors(t *testing.T) {
	output := newTestStereoToolOutput(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "9985") {
			t.Error("sent RadioText without the encoding it needs")
		}
		http.Error(w, "unknown field", http.StatusBadRequest)
	})

	err := output.Send(&core.StructuredText{Title: "Artist - Title"})
	for _, field := range []string{"Streaming Output Song", "Input character encoding"} {
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("Send() error = %v, want an error for %s", err, field)
		}
	}
}

func TestStereoToolOutput_ChecksResponseBody(t *testing.T) {
	const parserError = `{ "error 0": "ERROR_REACHED_END_WITHOUT_CLOSING_QUOTE", "error 1": "ERROR_NOT_ALL_BRACKETS_MATCHED" }`
	tests := []struct {
		name     string
		field    string
		response string
		wantErr  string
	}{
		{name: "plugin build without Song", field: "6751", response: `{ "6751": "ERROR_UNKNOWN_ID" }`},
		{name: "unknown encoding", field: "544", response: `{ "544": "ERROR_UNKNOWN_ID" }`, wantErr: "Input character encoding"},
		{name: "unknown RadioText", field: "9985", response: `{ "9985": "ERROR_UNKNOWN_ID" }`, wantErr: "FM RDS Radio Text"},
		{name: "refused RadioText", field: "9985", response: parserError, wantErr: "ERROR_REACHED_END"},
		{name: "refused Song", field: "6751", response: parserError, wantErr: "Streaming Output Song"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := newTestStereoToolOutput(t, func(w http.ResponseWriter, r *http.Request) {
				body := stereoToolStored
				if strings.Contains(r.URL.Path, tt.field) {
					body = tt.response
				}
				_, _ = w.Write([]byte(body))
			})

			err := output.Send(&core.StructuredText{Title: "Artist - Title"})
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Send() error = %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("Send() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func newTestStereoToolOutput(t *testing.T, handler http.HandlerFunc) *StereoToolOutput {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	addr := server.Listener.Addr().(*net.TCPAddr) // httptest always listens on TCP
	return NewStereoToolOutput("test", config.StereoToolOutputConfig{Hostname: addr.IP.String(), Port: addr.Port})
}
