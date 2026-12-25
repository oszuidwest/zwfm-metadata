package utils

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseJSONSettingsRejectsUnknownFields(t *testing.T) {
	type settings struct {
		Delay int `json:"delay"`
	}

	_, err := ParseJSONSettings[settings](json.RawMessage(`{"dealy":12}`))
	if err == nil || !strings.Contains(err.Error(), `unknown field "dealy"`) {
		t.Fatalf("ParseJSONSettings() error = %v, want unknown field \"dealy\"", err)
	}
}

func TestParseJSONSettingsRejectsMultipleValues(t *testing.T) {
	_, err := ParseJSONSettings[map[string]int](json.RawMessage(`{"first":1}{"second":2}`))
	if err == nil {
		t.Fatal("ParseJSONSettings() error = nil, want trailing data error")
	}
}
