// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Error represents an error returned by the Keenetic RCI API within a JSON response.
type Error struct {
	Status  string `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Command string `json:"command"`
}

func (e *Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("RCI error: %s (code: %s, cmd: %s)", e.Message, e.Code, e.Command)
	}
	return fmt.Sprintf("RCI error: %s (cmd: %s)", e.Status, e.Command)
}

// IsSessionBusy returns true if the error indicates the NDM process is currently busy.
func IsSessionBusy(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "busy") ||
		strings.Contains(strings.ToLower(err.Error()), "session")
}

// InspectResponse recursively inspects HTTP 200 RCI JSON bodies for embedded NDM error objects
// or nested status arrays (e.g. {"wireguard":{"asc":{"status":[{"status":"error",...}]}}}).
func InspectResponse(body []byte) error {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil
	}
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil
	}
	return inspectValue("", 0, root)
}

func inspectValue(path string, depth int, v any) error {
	switch node := v.(type) {
	case []any:
		for i, item := range node {
			childPath := fmt.Sprintf("%s[%d]", path, i)
			if path == "" {
				childPath = fmt.Sprintf("[%d]", i)
			}
			// Top-level array items are batch command results (treated as depth 0).
			nextDepth := depth + 1
			if depth == 0 {
				nextDepth = 0
			}
			if err := inspectValue(childPath, nextDepth, item); err != nil {
				return err
			}
		}
	case map[string]any:
		if err := inspectMapError(path, depth, node); err != nil {
			return err
		}
		keys := make([]string, 0, len(node))
		for k := range node {
			if k == "error" || k == "status" {
				continue
			}
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			childPath := k
			if path != "" {
				childPath = path + "." + k
			}
			if err := inspectValue(childPath, depth+1, node[k]); err != nil {
				return err
			}
		}
	}
	return nil
}

func inspectMapError(path string, depth int, m map[string]any) error {
	if rawErr, ok := m["error"]; ok {
		if errMap, ok := rawErr.(map[string]any); ok {
			return mapToRCIError(path, errMap)
		}
	}
	if rawStatus, ok := m["status"]; ok {
		switch st := rawStatus.(type) {
		case string:
			if depth == 0 && strings.EqualFold(st, "error") {
				return &Error{Status: st, Message: strField(m, "message"), Command: path}
			}
		case []any:
			for _, elem := range st {
				entry, ok := elem.(map[string]any)
				if !ok {
					continue
				}
				if strings.EqualFold(strField(entry, "status"), "error") {
					return mapToRCIError(path, entry)
				}
			}
		}
	}
	if depth == 0 && strings.EqualFold(strField(m, "message"), "error") {
		return &Error{Status: "error", Message: strField(m, "message"), Command: path}
	}
	return nil
}

func mapToRCIError(path string, m map[string]any) *Error {
	cmd := strField(m, "command")
	if cmd == "" {
		cmd = path
	}
	st := strField(m, "status")
	if st == "" {
		st = "error"
	}
	return &Error{
		Status:  st,
		Code:    strField(m, "code"),
		Message: strField(m, "message"),
		Command: cmd,
	}
}

func strField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}
