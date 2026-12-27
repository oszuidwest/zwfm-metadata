package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// ParseJSONSettings decodes a component's raw settings into T. Absent settings yield the zero value.
func ParseJSONSettings[T any](settings json.RawMessage) (T, error) {
	var result T
	if settings == nil {
		return result, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(settings))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, fmt.Errorf("failed to parse JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return result, fmt.Errorf("failed to parse JSON: unexpected trailing data")
	}
	return result, nil
}
