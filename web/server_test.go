package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

func TestServerStartReturnsBindFailure(t *testing.T) {
	listener, err := net.Listen("tcp", ":0") //nolint:gosec // Test-only listener reserves a wildcard port and serves no data.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	server := &Server{
		port:         listener.Addr().(*net.TCPAddr).Port,
		router:       core.NewMetadataRouter(),
		dashboardHub: utils.NewWebSocketHub("test"),
	}
	err = server.Start(context.Background())
	if _, ok := errors.AsType[*net.OpError](err); !ok {
		t.Fatalf("Start() error = %v, want bind failure", err)
	}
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
