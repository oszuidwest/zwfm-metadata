package core

import "testing"

func TestNewStructuredTextWithNilMetadata(t *testing.T) {
	got := NewStructuredText(nil)
	want := StructuredText{Separator: " - "}

	if got == nil {
		t.Fatal("NewStructuredText(nil) returned nil")
	}
	if *got != want {
		t.Errorf("NewStructuredText(nil) = %#v, want %#v", *got, want)
	}
}

func TestStructuredTextString(t *testing.T) {
	tests := []struct{ artist, title, want string }{
		{artist: "Artist", title: "Title", want: "Now: Artist, Title!"},
		{artist: "Artist", want: "Now: Artist!"},
		{title: "Title", want: "Now: Title!"},
	}
	for _, tt := range tests {
		st := StructuredText{Prefix: "Now: ", Artist: tt.artist, Separator: ", ", Title: tt.title, Suffix: "!"}
		if got := st.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}
