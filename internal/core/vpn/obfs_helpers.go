// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"fmt"
	"strings"
)

// ObfsString extracts a string or range ("min-max") obfuscation parameter value from an Obfs map.
func ObfsString(obfs map[string]interface{}, key string) string {
	v, ok := obfs[key]
	if !ok || v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case []string:
		if len(val) == 2 {
			return val[0] + "-" + val[1]
		}
		if len(val) == 1 {
			return val[0]
		}
	}
	return fmt.Sprintf("%v", v)
}

// ObfsBool evaluates a boolean obfuscation parameter value from an Obfs map.
func ObfsBool(obfs map[string]interface{}, key string) bool {
	s := strings.ToLower(strings.TrimSpace(ObfsString(obfs, key)))
	return s == "true" || s == "1" || s == "yes" || s == "on"
}
