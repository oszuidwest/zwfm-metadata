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
		{name: "keeps every measured character", in: "áàéèíìóòúùÑÇŞßĲâäêëîïôöûüñçşğĳα©‰Ğěňőπ£¹²³±İńűµ¿÷°¼½¾§ÁÀÉÈÍÌ", want: "áàéèíìóòúùÑÇŞßĲâäêëîïôöûüñçşğĳα©‰Ğěňőπ£¹²³±İńűµ¿÷°¼½¾§ÁÀÉÈÍÌ"},
		{name: "keeps every measured character, part two", in: "ÓÒÚÙŘČŠŽĐĿÂÄÊËÎÏÔÖÛÜřčšžđŀÃÅÆŒÝÕØÞŊŔĆŚŹŦãåæœŵýõøþŋŕćśźŧ", want: "ÓÒÚÙŘČŠŽĐĿÂÄÊËÎÏÔÖÛÜřčšžđŀÃÅÆŒÝÕØÞŊŔĆŚŹŦãåæœŵýõøþŋŕćśźŧ"},
		{name: "composes decomposed letters", in: "Cafe\u0301", want: "Café"},
		{name: "transliterates letters outside the table", in: "Łódź Ñandú ą", want: "Lódź Ñandú a"},
		{name: "transliterates letters sent with the wrong code", in: "ð ŷ ı", want: "d y i"},
		{name: "drops what has no mapping", in: "Кино 日本 🎵 end", want: "end"},
		{name: "drops control characters", in: "a\x07b\x7fc", want: "abc"},
		{name: "splits digraph letters by case", in: "\u01c8 \u01c9 \u01cb \u01cc \u01c5 \u01c6", want: "Lj lj Nj nj Dz dz"},
		{name: "plain apostrophes", in: "Don\u2019t \u2018Stop\u2019 \u201aa\u201b Rock\u00b4n", want: "Don't 'Stop' 'a' Rock'n"},
		{name: "plain double quotes", in: "\u201cHello\u201d \u201eWorld\u201d", want: `"Hello" "World"`},
		{name: "plain dashes", in: "Now \u2013 Then \u2014 Later \u2010a \u2011b \u2015c", want: "Now - Then - Later -a -b -c"},
		{name: "ellipsis as three dots", in: "Wait\u2026", want: "Wait..."},
		{name: "euro sign as EUR", in: "\u20ac5", want: "EUR5"},
		{name: "dollar sign as S", in: "Ke$ha", want: "KeSha"},
		{name: "plain spaces", in: "a\u00a0b\u2002c\u3000d\ne", want: "a b c d e"},
		{name: "replaces HTML tags by a space", in: "<b>Line</b><BR/>Two", want: "Line Two"},
		{name: "keeps a less-than sign that starts no tag", in: "AC</DC A <=> B<br>", want: "AC</DC A <=> B"},
		// 64 characters but 121 bytes, so counting bytes would remove the parentheses.
		{name: "keeps 64 characters", in: strings.Repeat("é", 57) + " (Live)", want: strings.Repeat("é", 57) + " (Live)"},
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
