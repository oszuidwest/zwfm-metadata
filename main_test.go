package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/inputs"
)

func TestSetupOutputTiming(t *testing.T) {
	tests := []struct {
		name           string
		settings       json.RawMessage
		expectedTiming core.OutputTiming
		wantError      bool
	}{
		{
			name:           "configured timings",
			settings:       json.RawMessage(`{"delay": 12, "fallbackDelay": 5}`),
			expectedTiming: core.OutputTiming{Delay: 12, FallbackDelay: 5},
		},
		{
			name:           "default fallback delay",
			settings:       json.RawMessage(`{"delay": 12}`),
			expectedTiming: core.OutputTiming{Delay: 12},
		},
		{
			name:      "invalid delay",
			settings:  json.RawMessage(`{"delay": "invalid"}`),
			wantError: true,
		},
		{
			name:      "unknown setting",
			settings:  json.RawMessage(`{"dealy": 12}`),
			wantError: true,
		},
		{
			name:      "negative delay",
			settings:  json.RawMessage(`{"delay": -1}`),
			wantError: true,
		},
		{
			name:      "negative fallback delay",
			settings:  json.RawMessage(`{"delay": 12, "fallbackDelay": -1}`),
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := core.NewMetadataRouter()
			input := inputs.NewTextInput("input", config.TextInputConfig{Text: "test"})
			if err := router.AddInput(input, core.InputSpec{}); err != nil {
				t.Fatalf("AddInput() error = %v", err)
			}
			outputCfg := config.OutputConfig{
				Type:     "file",
				Name:     "test-output",
				Inputs:   []string{"input"},
				Settings: tt.settings,
			}

			err := setupOutput(router, &outputCfg)
			if tt.wantError {
				if err == nil {
					t.Fatal("setupOutput() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("setupOutput() error = %v", err)
			}

			if got := router.GetOutputStatus()[0].OutputTiming; got != tt.expectedTiming {
				t.Errorf("output timing = %+v, want %+v", got, tt.expectedTiming)
			}
		})
	}
}

func TestExampleConfigComponents(t *testing.T) {
	appConfig, err := config.LoadConfig("config-example.json")
	if err != nil {
		t.Fatal(err)
	}
	router := core.NewMetadataRouter()
	for i := range appConfig.Inputs {
		if err := setupInput(router, &appConfig.Inputs[i]); err != nil {
			t.Fatalf("setup input %q: %v", appConfig.Inputs[i].Name, err)
		}
	}
	for i := range appConfig.Outputs {
		if err := setupOutput(router, &appConfig.Outputs[i]); err != nil {
			t.Fatalf("setup output %q: %v", appConfig.Outputs[i].Name, err)
		}
	}
}

func TestLoadConfigRefusesUnknownKeys(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(filename, []byte(`{"inputs": [{"filters": [{"patern": "jingle"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadConfig(filename); err == nil || !strings.Contains(err.Error(), `unknown field "patern"`) {
		t.Errorf("LoadConfig() error = %v, want the unknown key", err)
	}
}

func TestConfigReachesOutputFile(t *testing.T) {
	t.Chdir(t.TempDir())
	const configJSON = `{
		"inputs": [{
			"type": "dynamic", "name": "studio", "prefix": "Now: ", "suffix": " (live)",
			"filters": [{"type": "duration", "minSeconds": 30}, {"type": "pattern", "field": "artist", "pattern": "^Unknown$"}]
		}],
		"outputs": [{"type": "file", "name": "file", "inputs": ["studio"], "formatters": ["uppercase"], "settings": {"filename": "new/now.txt"}}]
	}`
	if err := os.WriteFile("config.json", []byte(configJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		appConfig, err := config.LoadConfig("config.json")
		if err != nil {
			t.Fatal(err)
		}
		router := core.NewMetadataRouter()
		err = errors.Join(setupInput(router, &appConfig.Inputs[0]), setupOutput(router, &appConfig.Outputs[0]), router.Start(t.Context()))
		if err != nil || appConfig.WebServerPort != 9000 {
			t.Fatalf("setup error = %v, port = %d, want no error and the default port 9000", err, appConfig.WebServerPort)
		}
		if err := router.Start(t.Context()); err == nil {
			t.Error("second Start() error = nil, want an error")
		}

		// The pattern clears the artist. The jingle is shorter than minSeconds, so the song stays.
		input, _ := router.GetInput("studio")
		studio := input.(*inputs.DynamicInput)
		song := &core.MetadataRequest{Artist: "Unknown", Title: "Rock &amp; Roll", Duration: "180"}
		jingle := &core.MetadataRequest{Artist: "Artist", Title: "Jingle", Duration: "5"}
		if err := errors.Join(studio.UpdateMetadata(song), studio.UpdateMetadata(jingle)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if content, err := os.ReadFile("new/now.txt"); err != nil || string(content) != "Now: ROCK & ROLL (live)" {
			t.Errorf("file = %q, %v, want %q", content, err, "Now: ROCK & ROLL (live)")
		}
	})
}
