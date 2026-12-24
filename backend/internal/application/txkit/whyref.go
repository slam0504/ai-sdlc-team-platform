package txkit

import (
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

// WhyRefDTO is the single shared JSON DTO for decision.WhyReference across HTTP and MCP boundaries.
type WhyRefDTO struct {
	SourceType        string    `json:"source_type"`
	SnapshotCASDigest string    `json:"snapshot_cas_digest"`
	SourceID          string    `json:"source_id,omitempty"`
	Summary           string    `json:"summary"`
	CapturedAt        time.Time `json:"captured_at,omitempty"`
}

// ToDomainWhyRefs converts WhyRefDTO slices into domain WhyReference values.
// When fallbackNow is non-nil, zero CapturedAt values are populated with *fallbackNow and normalized to UTC.
// When fallbackNow is nil, CapturedAt is preserved verbatim.
func ToDomainWhyRefs(in []WhyRefDTO, fallbackNow *time.Time) []decision.WhyReference {
	if len(in) == 0 {
		return nil
	}
	out := make([]decision.WhyReference, 0, len(in))
	for _, r := range in {
		ts := r.CapturedAt
		if fallbackNow != nil {
			if ts.IsZero() {
				ts = *fallbackNow
			}
			ts = ts.UTC()
		}
		out = append(out, decision.WhyReference{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        ts,
		})
	}
	return out
}

// FromDomainWhyRefs converts domain WhyReference values into WhyRefDTO slices.
func FromDomainWhyRefs(in []decision.WhyReference) []WhyRefDTO {
	if len(in) == 0 {
		return nil
	}
	out := make([]WhyRefDTO, 0, len(in))
	for _, r := range in {
		out = append(out, WhyRefDTO{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}
