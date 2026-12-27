package outputs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
)

func TestDLPlusFile(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "dlplus.txt")
	output := NewDLPlusOutput("test", config.DLPlusOutputConfig{Filename: filename})
	for _, tt := range []struct{ artist, title, text, tags string }{
		{title: "Welcome", text: "FM: Welcome", tags: "DL_PLUS_TAG=1 4 6\nDL_PLUS_ITEM_RUNNING=0\nDL_PLUS_ITEM_TOGGLE=1\n"},
		{artist: "Björk", title: "Jóga", text: "FM: Björk - Jóga", tags: "DL_PLUS_TAG=4 4 4\nDL_PLUS_TAG=1 12 3\nDL_PLUS_ITEM_RUNNING=1\nDL_PLUS_ITEM_TOGGLE=0\n"},
	} {
		st := core.NewStructuredText(&core.Metadata{Artist: tt.artist, Title: tt.title})
		st.Prefix = "FM: "
		// The router runs Start next to the first Send, so either can come last.
		if err := errors.Join(output.Send(st), output.Start(t.Context())); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(filename) //nolint:gosec // Path from t.TempDir.
		want := "##### parameters { #####\nDL_PLUS=1\n" + tt.tags + "##### parameters } #####\n" + tt.text
		if err != nil || string(content) != want {
			t.Errorf("file = %q, %v, want %q", content, err, want)
		}

		// A text that is not written must not change the toggle.
		output.settings.Filename = filepath.Dir(filename)
		if err := output.Send(&core.StructuredText{Title: "Lost"}); err == nil {
			t.Fatal("Send() to a directory: error = nil")
		}
		output.settings.Filename = filename
	}
}
