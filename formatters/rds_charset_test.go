package formatters

import (
	"strings"
	"testing"

	"zwfm-metadata/core"
)

func TestRDSFormatterCharacters(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "keeps Dutch letters", in: "Zoë Brontë - BLØF Citroën", want: "Zoë Brontë - BLØF Citroën"},
		{name: "keeps other table letters", in: "Straße Dvořák Čapek ñ å", want: "Straße Dvořák Čapek ñ å"},
		{name: "keeps every measured character", in: "áàéèíìóòúùÑÇŞßĲâäêëîïôöûüñçşğĳα©‰Ğěňőπ£¹²³±İńűµ¿÷°¼½¾§ÁÀÉÈÍÌ", want: "áàéèíìóòúùÑÇŞßĲâäêëîïôöûüñçşğĳα©‰Ğěňőπ£¹²³±İńűµ¿÷°¼½¾§ÁÀÉÈÍÌ"},
		{name: "keeps every measured character, part two", in: "ÓÒÚÙŘČŠŽĐĿÂÄÊËÎÏÔÖÛÜřčšžđŀÃÅÆŒÝÕØÞŊŔĆŚŹŦãåæœŵýõøþŋŕćśźŧ", want: "ÓÒÚÙŘČŠŽĐĿÂÄÊËÎÏÔÖÛÜřčšžđŀÃÅÆŒÝÕØÞŊŔĆŚŹŦãåæœŵýõøþŋŕćśźŧ"},
		{name: "composes decomposed letters", in: "Cafe\u0301", want: "Café"},
		{name: "transliterates letters outside the table", in: "Łódź Ñandú ą", want: "Lódź Ñandú a"},
		{name: "transliterates letters sent with the wrong code", in: "ð ŷ ı", want: "d y i"},
		{name: "drops what has no mapping", in: "Кино 日本 🎵 end", want: "end"},
		{name: "drops control characters", in: "a\x07b\x7fc", want: "abc"},
		{name: "keeps table symbols", in: "£5 20° §", want: "£5 20° §"},
		{name: "splits digraph letters by case", in: "\u01c8 \u01c9 \u01cb \u01cc \u01c5 \u01c6", want: "Lj lj Nj nj Dz dz"},
		{name: "plain apostrophes", in: "Don\u2019t \u2018Stop\u2019 \u201aa\u201b", want: "Don't 'Stop' 'a'"},
		{name: "plain double quotes", in: "\u201cHello\u201d \u201eWorld\u201d", want: `"Hello" "World"`},
		{name: "plain dashes", in: "Now \u2013 Then \u2014 Later \u2010a \u2011b \u2015c", want: "Now - Then - Later -a -b -c"},
		{name: "ellipsis as three dots", in: "Wait\u2026", want: "Wait..."},
		{name: "euro sign as EUR", in: "\u20ac5", want: "EUR5"},
		{name: "plain spaces", in: "a\u00a0b\u2002c\u2003d\u2009e\u200af\u202fg", want: "a b c d e f g"},
		// 57 characters but 107 bytes, so counting bytes would remove the parentheses.
		{name: "counts characters, not bytes", in: strings.Repeat("é", 50) + " (Live)", want: strings.Repeat("é", 50) + " (Live)"},
		{name: "keeps 64 characters", in: strings.Repeat("é", 64), want: strings.Repeat("é", 64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := core.NewStructuredText(&core.Metadata{Title: tt.in})
			new(RDSFormatter).Format(st)
			if st.Title != tt.want {
				t.Errorf("Title = %q, want %q", st.Title, tt.want)
			}
		})
	}
}

func TestRDSFormatterAllocationsPerCharacter(t *testing.T) {
	const chars = 100
	title := strings.Repeat("Ж", chars)

	allocs := testing.AllocsPerRun(10, func() {
		new(RDSFormatter).Format(core.NewStructuredText(&core.Metadata{Title: title}))
	})

	if allocs > 5*chars {
		t.Errorf("formatting %d characters outside the RDS set took %.0f allocations, want at most 5 each", chars, allocs)
	}
}
