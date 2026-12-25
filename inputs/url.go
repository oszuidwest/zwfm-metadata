package inputs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

// maxBodyBytes caps a feed response, measured after decompression.
const maxBodyBytes = 1 << 20

// firstRetry is the wait before the next poll when a poll leaves the input without
// available metadata. The wait doubles per poll until it reaches the polling interval.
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

// Start polls on the configured interval until context cancellation. It also polls as
// soon as the current metadata expires, and then a few more times with growing waits
// while the feed has no new metadata yet.
func (u *URLInput) Start(ctx context.Context) error {
	interval := time.Duration(u.settings.PollingInterval) * time.Second
	polls := time.NewTicker(interval)
	defer polls.Stop()

	extra := time.NewTimer(0)
	extra.Stop()
	defer extra.Stop()

	retry := firstRetry
	for {
		u.poll(ctx)

		extra.Stop()
		if metadata := u.GetMetadata(); metadata.IsAvailable() {
			retry = firstRetry
			if metadata.ExpiresAt != nil {
				// A later expiry is looked at again after the next regular poll.
				if until := time.Until(*metadata.ExpiresAt); until < interval {
					// Metadata is still available at ExpiresAt itself.
					extra.Reset(until + time.Nanosecond)
				}
			}
		} else if retry < interval {
			extra.Reset(retry)
			retry *= 2
		}

		select {
		case <-ctx.Done():
			return nil
		case <-polls.C:
		case <-extra.C:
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

	metadata := &core.Metadata{
		Title:     string(body),
		UpdatedAt: time.Now(),
	}

	if u.settings.JSONParsing && u.settings.JSONKey != "" {
		var ok bool
		metadata.Title, metadata.ExpiresAt, ok = u.parseJSON(body)
		if !ok {
			return
		}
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

	titleVal, found := extractJSONValue(data, u.settings.JSONKey)
	if !found {
		slog.Error("Cannot navigate JSON path", "input", u.GetName(), "path", u.settings.JSONKey)
		return "", nil, false
	}
	title = fmt.Sprint(titleVal)

	if u.settings.ExpiryKey == "" {
		return title, nil, true
	}

	expVal, found := extractJSONValue(data, u.settings.ExpiryKey)
	if !found {
		slog.Error("Cannot navigate expiry JSON path", "input", u.GetName(), "path", u.settings.ExpiryKey)
		return title, nil, true
	}
	expStr, isString := expVal.(string)
	if !isString {
		slog.Error("Expiry value is not a string", "input", u.GetName(), "value", expVal)
		return title, nil, true
	}

	t, err := time.Parse(cmp.Or(u.settings.ExpiryFormat, time.RFC3339), expStr)
	if err != nil {
		slog.Error("Failed to parse expiry time", "input", u.GetName(), "value", expStr, "error", err)
		return title, nil, true
	}
	return title, &t, true
}

func extractJSONValue(data any, keyPath string) (any, bool) {
	current := data
	for key := range strings.SplitSeq(keyPath, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
