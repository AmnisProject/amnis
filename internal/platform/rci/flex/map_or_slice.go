// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package flex

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// MapOrSlice handles RCI endpoints that return JSON arrays, maps, or null.
// Map entries are ordered deterministically by key.
type MapOrSlice[T any] []T

// UnmarshalJSON implements custom parsing for polymorphic JSON collections.
func (m *MapOrSlice[T]) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*m = nil
		return nil
	}

	switch trimmed[0] {
	case '[':
		var slice []T
		if err := json.Unmarshal(data, &slice); err != nil {
			return err
		}
		*m = slice
		return nil
	case '{':
		var dict map[string]T
		if err := json.Unmarshal(data, &dict); err != nil {
			return err
		}
		keys := make([]string, 0, len(dict))
		for k := range dict {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		slice := make([]T, 0, len(keys))
		for _, k := range keys {
			slice = append(slice, dict[k])
		}
		*m = slice
		return nil
	default:
		return fmt.Errorf("flex.MapOrSlice: expected array, object, or null, got %c", trimmed[0])
	}
}
