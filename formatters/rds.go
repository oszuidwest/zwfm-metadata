package formatters

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
	"zwfm-metadata/core"
)

const maxRDSLength = 64

// maxRDSAffix leaves 16 characters for the song, including the separator.
const maxRDSAffix = 48

// rdsCharset holds the non-ASCII characters of the basic RDS character set (IEC 62106-4
// Table 4) that Stereo Tool 11.06 puts on air with the code from that table, measured
// on its composite output. One row per table column. Other characters are transliterated.
const rdsCharset = "áàéèíìóòúùÑÇŞßĲ" +
	"âäêëîïôöûüñçşğĳ" +
	"α©‰Ğěňőπ£" +
	"¹²³±İńűµ¿÷°¼½¾§" +
	"ÁÀÉÈÍÌÓÒÚÙŘČŠŽĐĿ" +
	"ÂÄÊËÎÏÔÖÛÜřčšžđŀ" +
	"ÃÅÆŒÝÕØÞŊŔĆŚŹŦ" +
	"ãåæœŵýõøþŋŕćśźŧ"

var (
	// bracketRegex matches [...] and (...), the latter with one nested level.
	bracketRegex = regexp.MustCompile(`\s*(\(([^()]|\([^()]*\))*\)|\[[^\]]*\])`)
	featRegex    = regexp.MustCompile(`(?i) (feat\.?|ft\.?|featuring) .+$`)
	withRegex    = regexp.MustCompile(`(?i) (&|with) .+$`)
	remixRegex   = regexp.MustCompile(`(?i) - .*\b(Remix|Mix|Edit|Version|Instrumental|Acoustic|Live|Remaster|Radio)(ed|es)?\b.*$`)
)

// multiCharMappings maps Unicode characters that expand to multiple ASCII characters.
var multiCharMappings = map[rune]string{
	'ﬁ': "fi", 'ﬂ': "fl", 'ﬀ': "ff", 'ﬃ': "ffi", 'ﬄ': "ffl",
	'…': "...", '€': "EUR",
	'ﬅ': "st", 'ﬆ': "st",
	'ǈ': "Lj", 'ǉ': "lj", 'Ǉ': "LJ",
	'ǋ': "Nj", 'ǌ': "nj", 'Ǌ': "NJ",
	'ǅ': "Dz", 'ǆ': "dz", 'Ǆ': "DZ",
}

// nonASCIIToASCII maps characters that NFD does not split into a base letter and marks.
var nonASCIIToASCII = map[rune]rune{
	// Punctuation
	'‘': '\'', '’': '\'', '‚': '\'', '‛': '\'',
	'“': '"', '”': '"', '„': '"',
	'‐': '-', '‑': '-', '–': '-', '—': '-', '―': '-',
	// Spaces
	'\u00a0': ' ', '\u2002': ' ', '\u2003': ' ', '\u2009': ' ', '\u200a': ' ', '\u202f': ' ',
	// Nordic/Scandinavian
	'ø': 'o', 'Ø': 'O',
	// Icelandic
	'ð': 'd', 'Ð': 'D',
	// Slavic/Vietnamese
	'ł': 'l', 'Ł': 'L', 'đ': 'd', 'Đ': 'D', 'ħ': 'h', 'Ħ': 'H',
	// Turkish
	'ı': 'i',
	// Catalan
	'ŀ': 'l', 'Ŀ': 'L',
	// Sami
	'ŋ': 'n', 'Ŋ': 'N', 'ŧ': 't', 'Ŧ': 'T',
	// Additional stroke variants
	'ƀ': 'b', 'Ƀ': 'B', 'ɉ': 'j', 'Ɉ': 'J', 'ƶ': 'z', 'Ƶ': 'Z',
}

// RDSFormatter formats metadata for RDS RadioText display with 64-character limit.
type RDSFormatter struct{}

// Format transforms structured text to fit within RDS RadioText constraints.
// Shortening steps run in order until the text fits; truncation is the last resort.
func (r *RDSFormatter) Format(st *core.StructuredText) {
	st.Artist = cleanField(st.Artist)
	st.Title = cleanField(st.Title)
	st.Prefix = cleanAffix(st.Prefix)
	st.Suffix = cleanAffix(st.Suffix)

	if utf8.RuneCountInString(st.Prefix+st.Suffix) > maxRDSAffix && st.Len() > maxRDSLength {
		st.Prefix, st.Suffix = "", ""
	}
	if st.Len() <= maxRDSLength {
		return
	}

	// URL and text inputs deliver "Artist - Title" in one field.
	if artist, title, found := strings.Cut(st.Title, st.Separator); found && st.Artist == "" {
		st.Artist, st.Title = artist, title
	}

	steps := []struct {
		field *string
		re    *regexp.Regexp
	}{
		{&st.Title, bracketRegex},
		{&st.Artist, bracketRegex},
		{&st.Artist, featRegex},
		{&st.Artist, withRegex},
		{&st.Title, featRegex},
		{&st.Title, remixRegex},
	}

	for _, step := range steps {
		// A step never empties a field, such as the title "[Song] (Live)".
		if short := strings.TrimSpace(step.re.ReplaceAllString(*step.field, "")); short != "" {
			*step.field = short
		}
		if st.Len() <= maxRDSLength {
			return
		}
	}

	smartTruncate(st)
}

// cleanField converts text to the RDS character set with normalized spacing.
func cleanField(s string) string {
	return strings.Join(strings.Fields(stripHTMLTags(s)), " ")
}

// cleanAffix cleans a prefix or suffix but keeps the outer space that separates it from
// the metadata.
func cleanAffix(s string) string {
	cleaned := filterVisibleText(s)
	if cleaned == "" {
		return ""
	}
	if strings.TrimLeftFunc(s, unicode.IsSpace) != s {
		cleaned = " " + cleaned
	}
	if strings.TrimRightFunc(s, unicode.IsSpace) != s {
		cleaned += " "
	}
	return cleaned
}

// smartTruncate shortens artist and title to fit, preserving artist when possible.
func smartTruncate(st *core.StructuredText) {
	overhead := utf8.RuneCountInString(st.Prefix) + utf8.RuneCountInString(st.Suffix)
	if st.Artist != "" && st.Title != "" {
		overhead += utf8.RuneCountInString(st.Separator)
	}

	available := maxRDSLength - overhead
	artistLen := utf8.RuneCountInString(st.Artist)
	titleLen := utf8.RuneCountInString(st.Title)

	const minTitleLen = 10
	const ellipsis = "..."
	const ellipsisLen = 3

	switch {
	case artistLen <= available-minTitleLen-ellipsisLen:
		maxTitle := available - artistLen - ellipsisLen
		st.Title = truncateAtWord(st.Title, maxTitle) + ellipsis
	case titleLen <= available-minTitleLen-ellipsisLen:
		maxArtist := available - titleLen - ellipsisLen
		st.Artist = truncateAtWord(st.Artist, maxArtist) + ellipsis
	default:
		halfAvailable := (available - ellipsisLen*2) / 2
		st.Artist = truncateAtWord(st.Artist, halfAvailable) + ellipsis
		st.Title = truncateAtWord(st.Title, halfAvailable) + ellipsis
	}
}

func truncateAtWord(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}

	chars := []rune(s)
	if len(chars) <= maxRunes {
		return s
	}

	truncated := chars[:maxRunes]
	for i := maxRunes - 1; i >= maxRunes-10 && i >= 0; i-- {
		if truncated[i] == ' ' || truncated[i] == '-' || truncated[i] == ',' {
			return strings.TrimSpace(string(truncated[:i]))
		}
	}

	return strings.TrimSpace(string(truncated))
}

func stripHTMLTags(text string) string {
	doc, err := html.Parse(strings.NewReader(text))
	if err != nil {
		return filterVisibleText(text)
	}

	return filterVisibleText(extractText(doc))
}

func extractText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}

	var result strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		result.WriteString(extractText(c))
	}

	return result.String()
}

// filterVisibleText keeps printable ASCII and rdsCharset, turns line breaks and tabs into
// spaces, and transliterates the rest per character.
func filterVisibleText(text string) string {
	var b strings.Builder
	for _, r := range norm.NFC.String(text) {
		switch {
		case r >= 32 && r <= 126, strings.ContainsRune(rdsCharset, r):
			b.WriteRune(r)
		case r == '\n', r == '\r', r == '\t':
			b.WriteByte(' ')
		case r > 127:
			writeASCII(&b, r)
		}
	}
	return strings.TrimSpace(b.String())
}

// writeASCII writes the ASCII spelling of r, or nothing when it has none. NFD splits an
// accented letter, and only the base letter has a mapping.
func writeASCII(b *strings.Builder, r rune) {
	if mapped, ok := multiCharMappings[r]; ok {
		b.WriteString(mapped)
		return
	}
	for _, c := range norm.NFD.String(string(r)) {
		if c <= 127 {
			b.WriteRune(c)
		} else if mapped, ok := nonASCIIToASCII[c]; ok {
			b.WriteRune(mapped)
		}
	}
}
