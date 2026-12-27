package inputs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

// maxBodyBytes caps a feed response, measured after decompression.
const maxBodyBytes = 1 << 20

// firstRetry is the first wait after a poll that leaves the input without available metadata.
const firstRetry = time.Second

// URLInput polls an external URL for metadata with optional JSON parsing.
type URLInput struct {
	*core.InputBase
	settings config.URLInputConfig
}

// NewURLInput creates a URLInput with the given name and settings.
func NewURLInput(name string, settings *config.URLInputConfig) (*URLInput, error) {
	if settings == nil {
		return nil, errors.New("settings are required")
	}
	if err := utils.ValidateHTTPURL(settings.URL); err != nil {
		return nil, err
	}
	if settings.PollingInterval < 1 {
		return nil, fmt.Errorf("pollingInterval must be at least 1 second, got %d", settings.PollingInterval)
	}

	return &URLInput{
		InputBase: core.NewInputBase(name),
		settings:  *settings,
	}, nil
}

// Start polls until context cancellation. Every poll starts the interval again. The next
// poll comes sooner if the metadata expires before that, or if there is no available
// metadata. In that case the wait doubles each time, up to the interval.
func (u *URLInput) Start(ctx context.Context) error {
	interval := time.Duration(u.settings.PollingInterval) * time.Second
	retry := firstRetry
	for {
		next := time.Now().Add(interval)
		u.poll(ctx)

		if metadata := u.GetMetadata(); metadata.IsAvailable() {
			retry = firstRetry
			if expiry := metadata.ExpiresAt; expiry != nil && expiry.Before(next) {
				next = *expiry
			}
		} else if soon := time.Now().Add(retry); soon.Before(next) {
			next = soon
			retry *= 2
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Until(next)):
		}
	}
}

func (u *URLInput) poll(ctx context.Context) {
	resp, err := utils.Get(ctx, u.settings.URL)
	if err != nil {
		slog.Error("Failed to fetch data from URL input", "input", u.GetName(), "error", err)
		return
	}
	defer resp.Body.Close() //nolint:errcheck // Best-effort cleanup

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Error("URL input returned unsuccessful status", "input", u.GetName(), "status", resp.Status)
		return
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		slog.Error("Failed to read response from URL input", "input", u.GetName(), "error", err)
		return
	}
	if len(body) > maxBodyBytes {
		slog.Error("URL input response exceeds size limit", "input", u.GetName(), "limit_bytes", maxBodyBytes)
		return
	}

	metadata := &core.Metadata{UpdatedAt: time.Now()}
	if u.settings.JSONParsing {
		var ok bool
		metadata.Title, metadata.ExpiresAt, ok = u.parseJSON(body)
		if !ok {
			return
		}
	} else {
		metadata.Title = strings.TrimSpace(string(body))
	}

	u.SetMetadata(metadata)
}

// parseJSON rejects a missing title but ignores an invalid optional expiry.
func (u *URLInput) parseJSON(body []byte) (title string, expiresAt *time.Time, ok bool) {
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		slog.Error("Failed to parse JSON response", "input", u.GetName(), "error", err)
		return "", nil, false
	}

	title, found := extractJSONText(data, u.settings.JSONKey)
	if !found {
		slog.Error("No text at JSON path", "input", u.GetName(), "path", u.settings.JSONKey)
		return "", nil, false
	}

	if u.settings.ExpiryKey == "" {
		return title, nil, true
	}

	expStr, found := extractJSONText(data, u.settings.ExpiryKey)
	if !found {
		slog.Error("No text at expiry JSON path", "input", u.GetName(), "path", u.settings.ExpiryKey)
		return title, nil, true
	}

	t, err := time.Parse(cmp.Or(u.settings.ExpiryFormat, time.RFC3339), expStr)
	if err != nil {
		slog.Error("Failed to parse expiry time", "input", u.GetName(), "value", expStr, "error", err)
		return title, nil, true
	}
	return title, &t, true
}

// extractJSONText returns the text or number at keyPath, or no text for null.
func extractJSONText(data any, keyPath string) (text string, ok bool) {
	for key := range strings.SplitSeq(keyPath, ".") {
		object, _ := data.(map[string]any)
		if data, ok = object[key]; !ok {
			return "", false
		}
	}
	switch v := data.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(v), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	}
	return "", false
}
