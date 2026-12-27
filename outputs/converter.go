package outputs

import (
	"time"

	"zwfm-metadata/core"
)

// UniversalMetadata is the shared serialized output shape. ExpiresAt is the
// input's expiry and excludes the output delay.
type UniversalMetadata struct {
	Type              string     `json:"type,omitzero"`
	FormattedMetadata string     `json:"formatted_metadata"`
	SongID            string     `json:"songID,omitzero"`
	Title             string     `json:"title"`
	Artist            string     `json:"artist,omitzero"`
	Duration          string     `json:"duration,omitzero"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ExpiresAt         *time.Time `json:"expires_at,omitzero"`
	Source            string     `json:"source,omitzero"`
	SourceType        string     `json:"source_type,omitzero"`
}

// ConvertStructuredText uses the formatted title and artist. The song ID, duration and
// times come from the original metadata.
func ConvertStructuredText(st *core.StructuredText) *UniversalMetadata {
	original := st.Original
	if original == nil {
		original = &core.Metadata{UpdatedAt: time.Now()}
	}

	return &UniversalMetadata{
		FormattedMetadata: st.String(),
		SongID:            original.SongID,
		Title:             st.Title,
		Artist:            st.Artist,
		Duration:          original.Duration,
		UpdatedAt:         original.UpdatedAt,
		ExpiresAt:         original.ExpiresAt,
		Source:            st.InputName,
		SourceType:        st.InputType,
	}
}

// ToTemplateData converts UniversalMetadata to template data for payload mapping.
// Every field is always present, so an empty one does not render "<no value>".
func (um *UniversalMetadata) ToTemplateData() map[string]any {
	expiresAt := ""
	if um.ExpiresAt != nil {
		expiresAt = um.ExpiresAt.Format(time.RFC3339)
	}

	return map[string]any{
		"type":               um.Type,
		"formatted_metadata": um.FormattedMetadata,
		"songID":             um.SongID,
		"title":              um.Title,
		"artist":             um.Artist,
		"duration":           um.Duration,
		"updated_at":         um.UpdatedAt.Format(time.RFC3339),
		"expires_at":         expiresAt,
		"source":             um.Source,
		"source_type":        um.SourceType,
	}
}
