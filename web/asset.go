package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// asset is static content that is encoded once at startup and served as is.
type asset struct {
	contentType string
	plain       representation
	gzipped     representation // empty for formats that are already compressed
}

// representation is one encoding of an asset. Each encoding has its own strong ETag,
// because its bytes differ.
type representation struct {
	data []byte
	etag string
}

func newAsset(contentType string, data []byte) *asset {
	a := &asset{contentType: contentType, plain: newRepresentation(data)}
	if strings.HasPrefix(contentType, "text/") || contentType == "image/svg+xml" {
		a.gzipped = newRepresentation(compress(data))
	}
	return a
}

func newRepresentation(data []byte) representation {
	sum := sha256.Sum256(data)
	return representation{data: data, etag: fmt.Sprintf(`"%x"`, sum[:16])}
}

func compress(data []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(data) //nolint:errcheck,gosec // Writing to a bytes.Buffer cannot fail
	zw.Close()     //nolint:errcheck,gosec // Writing to a bytes.Buffer cannot fail
	return buf.Bytes()
}

// ServeHTTP lets browsers keep a copy, but makes them check it on every visit, so a new
// version shows up right away. ServeContent answers 304 when the copy is current.
func (a *asset) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	header := w.Header()
	header.Set("Content-Type", a.contentType)
	header.Set("Cache-Control", cacheControlNoCache)

	body := a.plain
	if a.gzipped.data != nil {
		header.Set("Vary", "Accept-Encoding")
		if acceptsGzip(req.Header.Values("Accept-Encoding")) {
			header.Set("Content-Encoding", "gzip")
			body = a.gzipped
		}
	}
	header.Set("ETag", body.etag)

	http.ServeContent(w, req, "", time.Time{}, bytes.NewReader(body.data))
}

// acceptsGzip reports whether the Accept-Encoding values allow gzip. An entry for gzip
// itself wins over "*", and a weight of zero is a refusal.
func acceptsGzip(acceptEncoding []string) bool {
	wildcard := false
	for entry := range strings.SplitSeq(strings.ToLower(strings.Join(acceptEncoding, ",")), ",") {
		coding, params, weighted := strings.Cut(entry, ";")
		accepted := true
		if weighted {
			weight, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(params), "q="), 64)
			accepted = err == nil && weight > 0
		}
		switch strings.TrimSpace(coding) {
		case "gzip":
			return accepted
		case "*":
			wildcard = accepted
		}
	}
	return wildcard
}
