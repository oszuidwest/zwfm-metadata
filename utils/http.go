package utils

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const maxBodyBytes = 4 << 10

// Without this check, requests can keep using an HTTP/2 connection that was dropped without
// a close, until the operating system gives up on it. On Linux that takes about 15 minutes.
func init() {
	http.DefaultTransport.(*http.Transport).HTTP2 = &http.HTTP2Config{
		SendPingTimeout: 15 * time.Second,
		PingTimeout:     5 * time.Second,
	}
}

// httpClient refuses redirects, which could forward credentials or turn a POST into a GET.
var httpClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Get issues an HTTP GET that does not follow redirects.
func Get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	return do(req)
}

func do(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", UserAgent())
	resp, err := httpClient.Do(req) //nolint:gosec // Targets are supplied by the operator.
	return resp, errors.Unwrap(err) // Do wraps every error in one with the full URL, which can hold a key.
}

// DoOK reports non-2xx responses, redirects included. For a 4xx or 5xx the error has up to 4 KiB of the body.
func DoOK(req *http.Request) error {
	resp, err := doStatusOK(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup
	return nil
}

// DoOKBody is DoOK that also returns up to 4 KiB of a 2xx response body.
func DoOKBody(req *http.Request) ([]byte, error) {
	resp, err := doStatusOK(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	return body, nil
}

func doStatusOK(req *http.Request) (*http.Response, error) {
	resp, err := do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup

	if resp.StatusCode < 400 {
		// The page of a redirect often shows the new address, key included.
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("status %d: read response body: %w", resp.StatusCode, err)
	}
	return nil, fmt.Errorf("status %d: %s", resp.StatusCode, body)
}

// ValidateHTTPURL accepts absolute HTTP and HTTPS URLs. Its errors leave out the URL, which can hold a key.
func ValidateHTTPURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid url: %w", errors.Unwrap(err))
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("url must use http or https scheme, got %q", parsed.Scheme)
	}
	if parsed.Host == "" {
		return errors.New("url must include a host")
	}
	return nil
}
