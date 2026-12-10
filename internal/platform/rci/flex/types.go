// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package flex

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Bool handles JSON booleans, nulls, and Keenetic RCI string states ("yes"/"no", "up"/"down", "true"/"false").
type Bool bool

// Value returns the underlying boolean value.
func (b Bool) Value() bool {
	return bool(b)
}

// UnmarshalJSON parses booleans, nulls, and RCI string states.
func (b *Bool) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*b = false
		return nil
	}

	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch val := v.(type) {
	case bool:
		*b = Bool(val)
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		*b = Bool(s == "yes" || s == "up" || s == "true" || s == "1" || s == "connected" || s == "running")
	default:
		return fmt.Errorf("flex.Bool: unexpected type %T", v)
	}
	return nil
}

// String handles strings, numbers, nulls, and Keenetic RCI objects carrying identifying fields.
type String string

// Value returns the underlying string value.
func (s String) Value() string {
	return string(s)
}

// UnmarshalJSON parses strings, numbers, nulls, and RCI polymorphic objects.
func (s *String) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*s = ""
		return nil
	}

	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch val := v.(type) {
	case string:
		*s = String(val)
	case float64:
		*s = String(strconv.FormatFloat(val, 'f', -1, 64))
	case map[string]any:
		for _, field := range []string{"title", "exact", "address", "name", "role"} {
			if str, ok := val[field].(string); ok {
				*s = String(str)
				return nil
			}
		}
		*s = String(fmt.Sprintf("%v", val))
	default:
		*s = String(fmt.Sprintf("%v", v))
	}
	return nil
}

// No represents the Keenetic RCI "no-flag" JSON pattern ({"no": true}).
type No struct {
	No bool `json:"no"`
}
