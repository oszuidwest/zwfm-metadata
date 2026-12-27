package outputs

import (
	"fmt"
	"log/slog"
	"strings"

	"zwfm-metadata/config"
	"zwfm-metadata/core"
	"zwfm-metadata/utils"
)

const (
	dlPlusTypeTitle  = 1
	dlPlusTypeArtist = 4
)

// DLPlusOutput writes DAB/DAB+ Dynamic Label Plus formatted metadata for ODR-PadEnc.
type DLPlusOutput struct {
	*core.OutputBase
	core.PassiveComponent
	settings    config.DLPlusOutputConfig
	toggleValue bool // Alternates between true/false to indicate content changes
}

// NewDLPlusOutput initializes a DL Plus file writer with the given settings.
func NewDLPlusOutput(name string, settings config.DLPlusOutputConfig) *DLPlusOutput {
	return &DLPlusOutput{OutputBase: core.NewOutputBase(name), settings: settings}
}

// Send writes metadata with DL Plus tags to the configured file.
func (o *DLPlusOutput) Send(st *core.StructuredText) error {
	toggle := !o.toggleValue
	if err := utils.WriteFile(o.settings.Filename, []byte(buildDLPlusContent(st, toggle))); err != nil {
		return fmt.Errorf("write DL Plus file: %w", err)
	}
	o.toggleValue = toggle

	slog.Debug("Wrote DL Plus", "output", o.GetName(), "filename", o.settings.Filename)
	return nil
}

func buildDLPlusContent(st *core.StructuredText, toggle bool) string {
	var content strings.Builder

	content.WriteString("##### parameters { #####\n")
	content.WriteString("DL_PLUS=1\n")

	if start, length, ok := st.ArtistRange(); ok {
		fmt.Fprintf(&content, "DL_PLUS_TAG=%d %d %d\n", dlPlusTypeArtist, start, length)
	}
	if start, length, ok := st.TitleRange(); ok {
		fmt.Fprintf(&content, "DL_PLUS_TAG=%d %d %d\n", dlPlusTypeTitle, start, length)
	}

	fmt.Fprintf(&content, "DL_PLUS_ITEM_RUNNING=%d\n", boolToInt(st.IsRunning()))
	fmt.Fprintf(&content, "DL_PLUS_ITEM_TOGGLE=%d\n", boolToInt(toggle))

	content.WriteString("##### parameters } #####\n")
	content.WriteString(st.String())

	return content.String()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
