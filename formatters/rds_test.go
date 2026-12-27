package formatters

import (
	"strings"
	"testing"

	"zwfm-metadata/core"
)

func TestRDSFormatterOverBudget(t *testing.T) {
	const artist = "Primary Artist"
	const title = "A Moderately Long Song Title For Radio"

	tests := []struct {
		name       string
		artist     string
		title      string
		wantArtist string
		wantTitle  string
	}{
		{
			name:       "remove nested title parentheses before artist parentheses",
			artist:     artist + " (Duo)",
			title:      title + " (Live at Wembley (Remastered 2009))",
			wantArtist: artist + " (Duo)",
			wantTitle:  title,
		},
		{
			name:       "remove title brackets",
			artist:     artist,
			title:      "[Official Video] " + title,
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "remove artist parentheses",
			artist:     artist + " (Guest Orchestra)",
			title:      title,
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "remove featured artist before artist after &",
			artist:     artist + " & Co featuring Guest Artist and Orchestra",
			title:      title,
			wantArtist: artist + " & Co",
			wantTitle:  title,
		},
		{
			name:       "remove artist after with",
			artist:     artist + " With Guest Orchestra",
			title:      title,
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "remove featured artist from title",
			artist:     artist,
			title:      title + " Feat. Guest Artist",
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "keep with and & in title",
			artist:     artist,
			title:      "A Moderately Long Song With Friends & Family For Radio",
			wantArtist: artist,
			wantTitle:  "A Moderately Long Song With Friends &...",
		},
		{
			name:       "keep title with hyphen or version word inside a word",
			artist:     artist,
			title:      "Anti-Hero on the Radio - Coloradio Lively Medley and More",
			wantArtist: artist,
			wantTitle:  "Anti-Hero on the Radio - Coloradio Lively...",
		},
		{
			name:       "remove remix suffix",
			artist:     artist,
			title:      title + " - Digitally Remastered in 2011",
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "split a combined field before removing the second artist",
			title:      artist + " & Guest Artist - " + title + " - radio remix",
			wantArtist: artist,
			wantTitle:  title,
		},
		{
			name:       "keep title that is all brackets",
			artist:     artist,
			title:      "[A Song Title] (Recorded Live at Wembley Stadium)",
			wantArtist: artist,
			wantTitle:  "[A Song Title] (Recorded Live at Wembley...",
		},
		{
			name:       "truncate both fields",
			artist:     strings.Repeat("A", 50),
			title:      strings.Repeat("B", 50),
			wantArtist: strings.Repeat("A", 27) + "...",
			wantTitle:  strings.Repeat("B", 27) + "...",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := core.NewStructuredText(&core.Metadata{Artist: tt.artist, Title: tt.title})
			if st.Len() <= maxRDSLength {
				t.Fatalf("test input length = %d, want over %d", st.Len(), maxRDSLength)
			}

			new(RDSFormatter).Format(st)

			if st.Artist != tt.wantArtist || st.Title != tt.wantTitle {
				t.Errorf("Format() = %q / %q, want %q / %q", st.Artist, st.Title, tt.wantArtist, tt.wantTitle)
			}
			if st.Len() > maxRDSLength {
				t.Errorf("formatted length = %d, want at most %d", st.Len(), maxRDSLength)
			}
		})
	}
}
