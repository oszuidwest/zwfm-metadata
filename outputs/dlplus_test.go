package outputs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

// The router runs Start next to the first Send, so either can come last.
func TestDLPlusStartKeepsText(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "dlplus.txt")
	output := NewDLPlusOutput("test", config.DLPlusOutputConfig{Filename: filename})
	if err := output.Send(&core.StructuredText{Title: "Welcome"}); err != nil {
		t.Fatal(err)
	}
	if err := output.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(filename) //nolint:gosec // Path from t.TempDir.
	if err != nil || !strings.HasSuffix(string(content), "\nWelcome") {
		t.Errorf("file after Start = %q, %v, want it to end with the sent text", content, err)
	}
}
