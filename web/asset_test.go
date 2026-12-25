package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"zwfm-metadata/core"
)

func getAsset(a *asset, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header = header
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

func TestAssetNegotiatesGzip(t *testing.T) {
	const page = "<p>dashboard</p>"
	tests := []struct {
		name           string
		acceptEncoding []string
		wantGzip       bool
	}{
		{name: "no header"},
		{name: "browser", acceptEncoding: []string{"gzip, deflate, br, zstd"}, wantGzip: true},
		{name: "separate headers", acceptEncoding: []string{"br", "GZIP"}, wantGzip: true},
		{name: "weighted", acceptEncoding: []string{"br;q=1.0, gzip; q=0.5"}, wantGzip: true},
		{name: "refused", acceptEncoding: []string{"gzip;q=0"}},
		{name: "refused despite wildcard", acceptEncoding: []string{"*, gzip;q=0.000"}},
		{name: "wildcard", acceptEncoding: []string{"br, *"}, wantGzip: true},
		{name: "refused wildcard", acceptEncoding: []string{"identity, *;q=0"}},
		{name: "accepted despite refused wildcard", acceptEncoding: []string{"gzip, *;q=0"}, wantGzip: true},
		{name: "other coding", acceptEncoding: []string{"br, x-gzipped"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getAsset(newAsset("text/html", []byte(page)), http.Header{"Accept-Encoding": tt.acceptEncoding})

			var body io.Reader = rec.Body
			if gotGzip := rec.Header().Get("Content-Encoding") == "gzip"; gotGzip != tt.wantGzip {
				t.Fatalf("gzip = %t, want %t", gotGzip, tt.wantGzip)
			} else if gotGzip {
				var err error
				if body, err = gzip.NewReader(rec.Body); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := io.ReadAll(body); err != nil || string(got) != page {
				t.Errorf("body = %q, %v, want %q", got, err, page)
			}
			if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
				t.Errorf("Vary = %q, want Accept-Encoding", got)
			}
		})
	}
}

func TestAssetRevalidation(t *testing.T) {
	a := newAsset("text/html", []byte("<p>dashboard</p>"))
	tests := []struct {
		name           string
		acceptEncoding string
		ifNoneMatch    string
		wantStatus     int
	}{
		{name: "plain copy", ifNoneMatch: a.plain.etag, wantStatus: http.StatusNotModified},
		{name: "gzip copy", acceptEncoding: "gzip", ifNoneMatch: a.gzipped.etag, wantStatus: http.StatusNotModified},
		{name: "weakened in a list", acceptEncoding: "gzip", ifNoneMatch: `"old", W/` + a.gzipped.etag, wantStatus: http.StatusNotModified},
		{name: "copy in the other encoding", ifNoneMatch: a.gzipped.etag, wantStatus: http.StatusOK},
		{name: "outdated copy", acceptEncoding: "gzip", ifNoneMatch: `"old"`, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getAsset(a, http.Header{"Accept-Encoding": {tt.acceptEncoding}, "If-None-Match": {tt.ifNoneMatch}})
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Cache-Control"); got != cacheControlNoCache {
				t.Errorf("Cache-Control = %q, want %q", got, cacheControlNoCache)
			}
		})
	}
}

func TestDashboardETagFollowsConfiguration(t *testing.T) {
	pageFor := func(stationName, brandColor string) *asset {
		t.Helper()
		server, err := NewServer(0, core.NewMetadataRouter(), stationName, brandColor)
		if err != nil {
			t.Fatal(err)
		}
		return server.assets["/{$}"]
	}

	page := pageFor("Station", "#e6007e")
	if restarted := pageFor("Station", "#e6007e"); restarted.plain.etag != page.plain.etag || restarted.gzipped.etag != page.gzipped.etag {
		t.Error("ETag changed without a configuration change")
	}
	for _, changed := range []*asset{pageFor("Station", "#00aaff"), pageFor("Other", "#e6007e")} {
		if changed.plain.etag == page.plain.etag || changed.gzipped.etag == page.gzipped.etag {
			t.Error("ETag did not change with the configuration")
		}
	}
}
