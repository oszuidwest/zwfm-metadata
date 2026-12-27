package core

import "unicode/utf8"

// StructuredText preserves field boundaries during formatting, enabling accurate
// position tracking for protocols like DAB+ Dynamic Label Plus.
type StructuredText struct {
	Original  *Metadata
	Prefix    string
	Artist    string
	Separator string
	Title     string
	Suffix    string
	InputName string
	InputType string
}

// NewStructuredText initializes a StructuredText with artist and title from the given metadata.
// Nil metadata produces an empty StructuredText.
func NewStructuredText(m *Metadata) *StructuredText {
	if m == nil {
		return &StructuredText{Separator: " - "}
	}

	return &StructuredText{
		Original:  m,
		Artist:    m.Artist,
		Separator: " - ",
		Title:     m.Title,
	}
}

// String assembles all fields into a single display string.
func (st *StructuredText) String() string {
	separator := ""
	if st.IsRunning() {
		separator = st.Separator
	}
	return st.Prefix + st.Artist + separator + st.Title + st.Suffix
}

// Len returns the rune count of the combined text for length-limited outputs.
func (st *StructuredText) Len() int {
	return utf8.RuneCountInString(st.String())
}

// ArtistRange reports whether the artist field is present, and if so,
// returns its start position and DL Plus-format length (actual_length - 1).
func (st *StructuredText) ArtistRange() (start, length int, ok bool) {
	if st.Artist == "" {
		return 0, 0, false
	}

	return utf8.RuneCountInString(st.Prefix), utf8.RuneCountInString(st.Artist) - 1, true
}

// TitleRange reports whether the title field is present, and if so,
// returns its start position and DL Plus-format length (actual_length - 1).
func (st *StructuredText) TitleRange() (start, length int, ok bool) {
	if st.Title == "" {
		return 0, 0, false
	}

	start = utf8.RuneCountInString(st.Prefix)
	if st.Artist != "" {
		start += utf8.RuneCountInString(st.Artist) + utf8.RuneCountInString(st.Separator)
	}

	return start, utf8.RuneCountInString(st.Title) - 1, true
}

// HasContent reports whether artist or title contains text.
func (st *StructuredText) HasContent() bool {
	return st.Artist != "" || st.Title != ""
}

// IsRunning reports whether both artist and title are present for DL Plus ITEM_RUNNING.
func (st *StructuredText) IsRunning() bool {
	return st.Artist != "" && st.Title != ""
}
