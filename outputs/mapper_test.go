package outputs

import (
	"reflect"
	"testing"
)

func TestPayloadMapperMapPayload(t *testing.T) {
	tests := []struct {
		name    string
		mapping map[string]any
		want    map[string]any
	}{
		{
			name: "objects in arrays expand templates and a failed template is empty",
			mapping: map[string]any{
				"event": map[string]any{
					"items": []any{
						map[string]any{"track": "{{.title}}", "performer": "{{.artist}}"},
						map[string]any{"summary": "{{.artist}} - {{.title}}"},
					},
				},
				"failed": `Song: {{slice .title 0 30}}`,
			},
			want: map[string]any{
				"event": map[string]any{
					"items": []any{
						map[string]any{"track": "Test Song", "performer": "Test Artist"},
						map[string]any{"summary": "Test Artist - Test Song"},
					},
				},
				"failed": "",
			},
		},
		{
			// Only objects inside arrays are expanded, so a template string stays as written.
			name:    "other array values pass through",
			mapping: map[string]any{"items": []any{"static text", "{{.title}}", float64(123), true, nil}},
			want:    map[string]any{"items": []any{"static text", "{{.title}}", float64(123), true, nil}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pm, err := NewPayloadMapper(tt.mapping)
			if err != nil {
				t.Fatalf("NewPayloadMapper() error = %v", err)
			}
			got := pm.MapPayload(map[string]any{"title": "Test Song", "artist": "Test Artist"})
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MapPayload() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestNewPayloadMapperRejectsInvalidTemplate(t *testing.T) {
	_, err := NewPayloadMapper(map[string]any{"title": "{{"})
	if err == nil {
		t.Fatal("NewPayloadMapper() error = nil, want invalid template error")
	}
}
