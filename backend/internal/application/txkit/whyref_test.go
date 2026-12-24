package txkit

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

type legacyHTTPWhyRefDTO struct {
	SourceType        string    `json:"source_type"`
	SnapshotCASDigest string    `json:"snapshot_cas_digest"`
	SourceID          string    `json:"source_id,omitempty"`
	Summary           string    `json:"summary"`
	CapturedAt        time.Time `json:"captured_at"`
}

func TestWhyRefDTO_JSONEquivalenceWithLegacyHTTPDTO(t *testing.T) {
	t.Parallel()

	fixedZone := time.FixedZone("UTC+8", 8*3600)
	nonZeroUTC := time.Date(2026, 12, 24, 10, 15, 30, 0, time.UTC)
	nonZeroOffset := time.Date(2026, 12, 24, 18, 15, 30, 0, fixedZone)

	cases := []struct {
		name       string
		sourceID   string
		capturedAt time.Time
	}{
		{
			name:       "zero_time_empty_source_id",
			sourceID:   "",
			capturedAt: time.Time{},
		},
		{
			name:       "zero_time_with_source_id",
			sourceID:   "doc-123",
			capturedAt: time.Time{},
		},
		{
			name:       "nonzero_utc_empty_source_id",
			sourceID:   "",
			capturedAt: nonZeroUTC,
		},
		{
			name:       "nonzero_offset_with_source_id",
			sourceID:   "pr-456",
			capturedAt: nonZeroOffset,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			unified := WhyRefDTO{
				SourceType:        "doc",
				SnapshotCASDigest: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
				SourceID:          tc.sourceID,
				Summary:           "Evidence summary",
				CapturedAt:        tc.capturedAt,
			}
			legacy := legacyHTTPWhyRefDTO{
				SourceType:        unified.SourceType,
				SnapshotCASDigest: unified.SnapshotCASDigest,
				SourceID:          unified.SourceID,
				Summary:           unified.Summary,
				CapturedAt:        unified.CapturedAt,
			}

			gotBytes, err := json.Marshal(unified)
			if err != nil {
				t.Fatalf("marshal WhyRefDTO: %v", err)
			}
			wantBytes, err := json.Marshal(legacy)
			if err != nil {
				t.Fatalf("marshal legacyHTTPWhyRefDTO: %v", err)
			}
			if string(gotBytes) != string(wantBytes) {
				t.Fatalf("JSON mismatch:\ngot:  %s\nwant: %s", string(gotBytes), string(wantBytes))
			}

			var decodedUnified WhyRefDTO
			if err := json.Unmarshal(wantBytes, &decodedUnified); err != nil {
				t.Fatalf("unmarshal WhyRefDTO: %v", err)
			}
			var decodedLegacy legacyHTTPWhyRefDTO
			if err := json.Unmarshal(wantBytes, &decodedLegacy); err != nil {
				t.Fatalf("unmarshal legacyHTTPWhyRefDTO: %v", err)
			}
			if decodedUnified.SourceType != decodedLegacy.SourceType ||
				decodedUnified.SnapshotCASDigest != decodedLegacy.SnapshotCASDigest ||
				decodedUnified.SourceID != decodedLegacy.SourceID ||
				decodedUnified.Summary != decodedLegacy.Summary ||
				!decodedUnified.CapturedAt.Equal(decodedLegacy.CapturedAt) {
				t.Fatalf("unmarshal mismatch: got=%+v want=%+v", decodedUnified, decodedLegacy)
			}
		})
	}

	t.Run("unmarshal_omitted_captured_at", func(t *testing.T) {
		t.Parallel()
		raw := []byte(`{"source_type":"doc","snapshot_cas_digest":"sha256:abc","summary":"No timestamp"}`)
		var decodedUnified WhyRefDTO
		var decodedLegacy legacyHTTPWhyRefDTO
		if err := json.Unmarshal(raw, &decodedUnified); err != nil {
			t.Fatalf("unmarshal WhyRefDTO: %v", err)
		}
		if err := json.Unmarshal(raw, &decodedLegacy); err != nil {
			t.Fatalf("unmarshal legacyHTTPWhyRefDTO: %v", err)
		}
		if !decodedUnified.CapturedAt.IsZero() || !decodedLegacy.CapturedAt.IsZero() {
			t.Fatalf("expected zero CapturedAt, got unified=%v legacy=%v", decodedUnified.CapturedAt, decodedLegacy.CapturedAt)
		}
		if decodedUnified.SourceID != decodedLegacy.SourceID || decodedUnified.Summary != decodedLegacy.Summary {
			t.Fatalf("unexpected decoded mismatch: got=%+v want=%+v", decodedUnified, decodedLegacy)
		}
	})
}

func TestToDomainWhyRefs_And_FromDomainWhyRefs(t *testing.T) {
	t.Parallel()

	if got := ToDomainWhyRefs(nil, nil); got != nil {
		t.Fatalf("expected nil for nil input with nil fallback, got %#v", got)
	}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	if got := ToDomainWhyRefs([]WhyRefDTO{}, &now); got != nil {
		t.Fatalf("expected nil for empty slice with non-nil fallback, got %#v", got)
	}
	if got := FromDomainWhyRefs(nil); got != nil {
		t.Fatalf("expected nil from FromDomainWhyRefs(nil), got %#v", got)
	}
	if got := FromDomainWhyRefs([]decision.WhyReference{}); got != nil {
		t.Fatalf("expected nil from FromDomainWhyRefs(empty), got %#v", got)
	}

	nonZeroOffset := time.Date(2026, 12, 24, 9, 30, 0, 0, time.FixedZone("UTC+2", 2*3600))
	input := []WhyRefDTO{
		{
			SourceType:        "doc",
			SnapshotCASDigest: "sha256:aaa",
			SourceID:          "src-1",
			Summary:           "Zero timestamp",
		},
		{
			SourceType:        "pr",
			SnapshotCASDigest: "sha256:bbb",
			Summary:           "Explicit timestamp",
			CapturedAt:        nonZeroOffset,
		},
	}

	// nil fallback preserves CapturedAt verbatim (httpapi semantics).
	preserved := ToDomainWhyRefs(input, nil)
	if len(preserved) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(preserved))
	}
	if !preserved[0].CapturedAt.IsZero() {
		t.Fatalf("expected zero CapturedAt preserved when fallbackNow is nil, got %v", preserved[0].CapturedAt)
	}
	if preserved[1].CapturedAt != nonZeroOffset {
		t.Fatalf("expected original CapturedAt preserved verbatim, got %v want %v", preserved[1].CapturedAt, nonZeroOffset)
	}

	// Round-trip FromDomainWhyRefs preserves all fields.
	roundTripped := FromDomainWhyRefs(preserved)
	if !reflect.DeepEqual(roundTripped, input) {
		t.Fatalf("round-trip mismatch:\ngot:  %#v\nwant: %#v", roundTripped, input)
	}

	// Non-nil fallback fills zero CapturedAt with fallbackNow.UTC() and normalizes non-zero to UTC (agentbridge semantics).
	normalized := ToDomainWhyRefs(input, &now)
	if len(normalized) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(normalized))
	}
	if !normalized[0].CapturedAt.Equal(now.UTC()) || normalized[0].CapturedAt.Location() != time.UTC {
		t.Fatalf("expected zero CapturedAt filled with fallbackNow.UTC(), got %v (loc=%v)", normalized[0].CapturedAt, normalized[0].CapturedAt.Location())
	}
	if !normalized[1].CapturedAt.Equal(nonZeroOffset.UTC()) || normalized[1].CapturedAt.Location() != time.UTC {
		t.Fatalf("expected explicit CapturedAt converted to UTC, got %v (loc=%v)", normalized[1].CapturedAt, normalized[1].CapturedAt.Location())
	}
}
