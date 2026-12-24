package gate

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
)

func TestBindingsPortBoundary_RoundTripAndEmpty(t *testing.T) {
	t.Parallel()

	if got := bindingsToPortMap(nil); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty map for nil entries, got %#v", got)
	}
	if got := bindingsToPortMap([]gate.BindingEntry{}); len(got) != 0 || got == nil {
		t.Fatalf("expected non-nil empty map for empty entries, got %#v", got)
	}
	if got, err := bindingsFromPortMap(nil); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) for nil map, got (%#v, %v)", got, err)
	}
	if got, err := bindingsFromPortMap(map[string]any{}); err != nil || got != nil {
		t.Fatalf("expected (nil, nil) for empty map, got (%#v, %v)", got, err)
	}

	entries := []gate.BindingEntry{
		{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:abc"},
		{Key: "active_paying_customers", Kind: gate.BindingKindInt, IntValue: 42},
		{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "0000000000000000000000000000000000000000"},
	}
	portMap := bindingsToPortMap(entries)
	wantPortMap := map[string]any{
		"spec_manifest":           "sha256:abc",
		"active_paying_customers": 42,
		"base_commit":             "0000000000000000000000000000000000000000",
	}
	if !reflect.DeepEqual(portMap, wantPortMap) {
		t.Fatalf("port map mismatch: got=%#v want=%#v", portMap, wantPortMap)
	}

	decoded, err := bindingsFromPortMap(portMap)
	if err != nil {
		t.Fatalf("bindingsFromPortMap failed: %v", err)
	}
	wantSorted := []gate.BindingEntry{
		{Key: "active_paying_customers", Kind: gate.BindingKindInt, IntValue: 42},
		{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "0000000000000000000000000000000000000000"},
		{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:abc"},
	}
	if !reflect.DeepEqual(decoded, wantSorted) {
		t.Fatalf("decoded sorted entries mismatch:\ngot:  %#v\nwant: %#v", decoded, wantSorted)
	}
}

func TestBindingsFromPortMap_DecodesSupportedTypes(t *testing.T) {
	t.Parallel()

	raw := map[string]any{
		"k_str":     "hello",
		"k_int":     int(7),
		"k_int64":   int64(88),
		"k_float64": float64(99),
		"k_jsonnum": json.Number("123"),
	}
	got, err := bindingsFromPortMap(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []gate.BindingEntry{
		{Key: "k_float64", Kind: gate.BindingKindInt, IntValue: 99},
		{Key: "k_int", Kind: gate.BindingKindInt, IntValue: 7},
		{Key: "k_int64", Kind: gate.BindingKindInt, IntValue: 88},
		{Key: "k_jsonnum", Kind: gate.BindingKindInt, IntValue: 123},
		{Key: "k_str", Kind: gate.BindingKindString, StringValue: "hello"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded mismatch:\ngot:  %#v\nwant: %#v", got, want)
	}
}

func TestBindingsFromPortMap_RejectsInvalidValuesFailClosed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  map[string]any
	}{
		{
			name: "non_integer_json_number",
			raw:  map[string]any{"count": json.Number("3.14")},
		},
		{
			name: "invalid_json_number",
			raw:  map[string]any{"count": json.Number("not-a-num")},
		},
		{
			name: "bool_unsupported",
			raw:  map[string]any{"flag": true},
		},
		{
			name: "map_unsupported",
			raw:  map[string]any{"nested": map[string]any{"a": 1}},
		},
		{
			name: "slice_unsupported",
			raw:  map[string]any{"list": []string{"a", "b"}},
		},
		{
			name: "nil_value_unsupported",
			raw:  map[string]any{"empty": nil},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := bindingsFromPortMap(tc.raw); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
