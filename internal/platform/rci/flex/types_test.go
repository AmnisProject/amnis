// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package flex

import (
	"encoding/json"
	"testing"
)

func TestBool_UnmarshalJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		data    string
		want    Bool
		wantErr bool
	}{
		{`true`, true, false},
		{`false`, false, false},
		{`null`, false, false},
		{`"yes"`, true, false},
		{`"no"`, false, false},
		{`"up"`, true, false},
		{`"connected"`, true, false},
		{`"running"`, true, false},
		{`"1"`, true, false},
		{`123`, false, true},
	}

	for _, tt := range tests {
		var b Bool
		err := json.Unmarshal([]byte(tt.data), &b)
		if (err != nil) != tt.wantErr {
			t.Errorf("UnmarshalJSON(%s) error = %v, wantErr %v", tt.data, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && b != tt.want {
			t.Errorf("UnmarshalJSON(%s) = %v, want %v", tt.data, b, tt.want)
		}
	}
}

func TestString_UnmarshalJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		data string
		want String
	}{
		{`"hello"`, "hello"},
		{`null`, ""},
		{`{"title": "Keenetic"}`, "Keenetic"},
		{`{"exact": "exact value"}`, "exact value"},
		{`{"address": "1.1.1.1"}`, "1.1.1.1"},
		{`{"name": "iface0"}`, "iface0"},
		{`{"role": "wan"}`, "wan"},
		{`1234567`, "1234567"},
	}

	for _, tt := range tests {
		var s String
		if err := json.Unmarshal([]byte(tt.data), &s); err != nil {
			t.Errorf("UnmarshalJSON(%s) unexpected error: %v", tt.data, err)
			continue
		}
		if s.Value() != string(tt.want) {
			t.Errorf("UnmarshalJSON(%s) = %q, want %q", tt.data, s.Value(), tt.want)
		}
	}
}

func TestMapOrSlice_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	var fromNull MapOrSlice[string]
	if err := json.Unmarshal([]byte(`null`), &fromNull); err != nil || fromNull != nil {
		t.Fatalf("null unmarshal: got %v, err=%v", fromNull, err)
	}

	var fromArray MapOrSlice[string]
	if err := json.Unmarshal([]byte(`["b","a"]`), &fromArray); err != nil || len(fromArray) != 2 || fromArray[0] != "b" {
		t.Fatalf("array unmarshal: got %v, err=%v", fromArray, err)
	}

	var fromMap MapOrSlice[string]
	if err := json.Unmarshal([]byte(`{"z":"last","a":"first"}`), &fromMap); err != nil {
		t.Fatalf("map unmarshal error: %v", err)
	}
	if len(fromMap) != 2 || fromMap[0] != "first" || fromMap[1] != "last" {
		t.Fatalf("expected deterministic sorted map order, got %v", fromMap)
	}
}
