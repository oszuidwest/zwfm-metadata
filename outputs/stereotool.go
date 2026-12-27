package outputs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/formatters"
	"zwfm-metadata/utils"
)

// StereoToolOutput sends RDS and streaming metadata to Stereo Tool.
type StereoToolOutput struct {
	*core.OutputBase
	core.PassiveComponent
	settings config.StereoToolOutputConfig
}

// NewStereoToolOutput creates a Stereo Tool metadata output.
func NewStereoToolOutput(name string, settings config.StereoToolOutputConfig) *StereoToolOutput {
	return &StereoToolOutput{OutputBase: core.NewOutputBase(name), settings: settings}
}

// Send updates Stereo Tool's RDS and streaming metadata fields concurrently because
// they are independent; a failing field does not stop the other.
func (i *StereoToolOutput) Send(st *core.StructuredText) error {
	metadata := st.String()
	var songErr, radioTextErr error
	var wg sync.WaitGroup
	// Stereo Tool 10.75 and 11.05 use these metadata field IDs.
	wg.Go(func() {
		songErr = i.updateField("6751", "Streaming Output Song", metadata)
		// The generic plugin build has no Song field.
		if errors.Is(songErr, errStereoToolUnknownField) {
			slog.Debug("Skipped Stereo Tool field", "output", i.GetName(), "field", "Streaming Output Song")
			songErr = nil
		}
	})
	wg.Go(func() {
		// 2 is "Raw RDS characters". With UTF-8, Stereo Tool sends $ and some others with a
		// wrong code. Stereo Tool 11.05 ignores this field when RadioText is in the same request.
		radioTextErr = i.updateField("544", "Input character encoding", "2")
		if radioTextErr == nil {
			radioTextErr = i.updateField("9985", "FM RDS Radio Text", formatters.EncodeRDS(rdsTextEscaper.Replace(metadata)))
		}
	})
	wg.Wait()
	return errors.Join(songErr, radioTextErr)
}

// rdsTextEscaper escapes what Stereo Tool reads as RDS text formatting: "/" separates
// texts, ":" ends a display time, "<", ">" and "|" scroll and wrap, "\\" starts a command.
var rdsTextEscaper = strings.NewReplacer(`\`, `\\`, `/`, `\/`, `:`, `\:`, `<`, `\<`, `>`, `\>`, `|`, `\|`)

var errStereoToolUnknownField = errors.New("stereo tool does not know this field")

// stereoToolQuote quotes a value for Stereo Tool's JSON reader, which decodes no escapes
// and ends a value at its quote character. It accepts single quotes too, so a double
// quote survives unless the value also holds an apostrophe; then it becomes one.
func stereoToolQuote(value string) string {
	if !strings.Contains(value, `"`) {
		return `"` + value + `"`
	}
	if !strings.Contains(value, `'`) {
		return `'` + value + `'`
	}
	return `"` + strings.ReplaceAll(value, `"`, `'`) + `"`
}

func (i *StereoToolOutput) updateField(id, fieldName, value string) error {
	payload := `{"` + id + `":{"forced":"1","new_value":` + stereoToolQuote(value) + `}}`

	escapedPayload := strings.ReplaceAll(url.QueryEscape(payload), "+", "%20")
	host := joinHostPort(i.settings.Hostname, i.settings.Port)
	requestURL := "http://" + host + "/json-1/lis" + escapedPayload

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, requestURL, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to create request for %s: %w", fieldName, err)
	}

	body, err := utils.DoOKBody(req)
	if err != nil {
		return fmt.Errorf("failed to update %s: %w", fieldName, err)
	}
	// Stereo Tool answers a refused update with 200 too, and only a stored value has value_text.
	if !bytes.Contains(body, []byte(`"value_text"`)) {
		if bytes.Contains(body, []byte("ERROR_UNKNOWN_ID")) {
			return fmt.Errorf("failed to update %s: %w", fieldName, errStereoToolUnknownField)
		}
		return fmt.Errorf("failed to update %s: %s", fieldName, body)
	}

	slog.Debug("Updated Stereo Tool field", "output", i.GetName(), "field", fieldName, "value", value)
	return nil
}
