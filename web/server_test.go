package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/inputs"
	"zwfm-metadata/outputs"
	"zwfm-metadata/utils"
)

func TestNewServerReturnsBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", ":0") //nolint:gosec // Test-only listener reserves a wildcard port and serves no data.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	_, err = NewServer(listener.Addr().(*net.TCPAddr).Port, core.NewMetadataRouter(), "", "#e6007e")
	if _, ok := errors.AsType[*net.OpError](err); !ok {
		t.Fatalf("NewServer() error = %v, want bind failure", err)
	}
}

func TestServerRoutesDynamicInputAndOutputs(t *testing.T) {
	router := core.NewMetadataRouter()
	input, inputErr := inputs.NewDynamicInput("studio", config.DynamicInputConfig{Secret: "s3cret"})
	output, outputErr := outputs.NewHTTPOutput("api", config.HTTPOutputConfig{Endpoints: []config.HTTPEndpoint{{Path: "/now"}}})
	if inputErr != nil || outputErr != nil {
		t.Fatalf("NewDynamicInput() error = %v, NewHTTPOutput() error = %v", inputErr, outputErr)
	}
	err := errors.Join(router.AddInput(input, core.InputSpec{}), router.AddOutput(output, core.OutputSpec{Inputs: []string{"studio"}}))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(0, router, "", "#e6007e")
	if err != nil {
		t.Fatal(err)
	}
	go server.Start(t.Context()) //nolint:errcheck // A server that does not start fails the requests below.

	for _, tt := range []struct {
		path string
		want int
	}{
		{"/now", http.StatusNoContent}, // the route of the output, which has nothing to serve yet
		{"/input/dynamic?input=studio&secret=wrong&title=Refused", http.StatusBadRequest}, // also as the first update
		{"/input/dynamic?input=studio&secret=s3cret&songID=7&artist=Artist&title=Title&duration=180", http.StatusOK},
		{"/input/dynamic?input=studio&secret=s3cret&artist=Artist", http.StatusBadRequest},
		{"/input/dynamic?input=studio&secret=wrong&title=Refused", http.StatusBadRequest},
	} {
		resp, err := utils.Get(t.Context(), fmt.Sprintf("http://localhost:%d%s", server.listener.Addr().(*net.TCPAddr).Port, tt.path))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tt.want {
			t.Errorf("GET %s = %d, want %d", tt.path, resp.StatusCode, tt.want)
		}
	}
	want := core.CleanMetadata{SongID: "7", Artist: "Artist", Title: "Title", Duration: "180"}
	if got := router.GetInputStatus()[0].Metadata; got == nil || *got != want {
		t.Errorf("metadata of the input = %+v, want %+v", got, want)
	}
}

func TestDashboardEscapesStationName(t *testing.T) {
	page := dashboardHTML(`"Zuid" <West>`, "", "", "")
	if strings.Contains(page, `"Zuid"`) || strings.Contains(page, "<West>") || !strings.Contains(page, "&#34;Zuid&#34; &lt;West&gt;") {
		t.Error("the station name is not escaped")
	}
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
	t.Cleanup(func() { _ = server.listener.Close() })

	synctest.Test(t, func(t *testing.T) {
		client := httptest.NewTestServer(t, http.HandlerFunc(server.dashboardHub.HandleConnection)).Client()
		// The page may miss one heartbeat without dropping the connection.
		ctx, cancel := context.WithTimeout(t.Context(), silenceTimeout/2)
		defer cancel()
		go server.startPeriodicDashboardUpdates(ctx)
		conn, _, err := websocket.Dial(ctx, "ws://example.com", &websocket.DialOptions{HTTPClient: client}) //nolint:bodyclose // The library closes it
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseNow() //nolint:errcheck // Best-effort cleanup

		for _, want := range []string{`{"inputs":[],"outputs":[]}`, `{"type":"heartbeat"}`} {
			_, got, err := conn.Read(ctx)
			if err != nil || string(got) != want {
				t.Fatalf("message = %s, %v, want %s within %v", got, err, want, silenceTimeout/2)
			}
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
