package formatters

import (
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"zwfm-metadata/core"
)

// LowercaseFormatter converts artist and title to lowercase.
type LowercaseFormatter struct{}

// Format transforms artist and title fields to lowercase.
func (l *LowercaseFormatter) Format(st *core.StructuredText) {
	st.Artist = strings.ToLower(st.Artist)
	st.Title = strings.ToLower(st.Title)
}

// UppercaseFormatter converts artist and title to uppercase.
type UppercaseFormatter struct{}

// Format transforms artist and title fields to uppercase.
func (u *UppercaseFormatter) Format(st *core.StructuredText) {
	st.Artist = strings.ToUpper(st.Artist)
	st.Title = strings.ToUpper(st.Title)
}

// UcwordsFormatter capitalizes the first letter of each word (title case).
type UcwordsFormatter struct{}

// Format transforms artist and title fields to title case.
func (u *UcwordsFormatter) Format(st *core.StructuredText) {
	caser := cases.Title(language.English)
	st.Artist = caser.String(strings.ToLower(st.Artist))
	st.Title = caser.String(strings.ToLower(st.Title))
}
