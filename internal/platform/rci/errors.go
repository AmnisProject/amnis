// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"encoding/json"
	"fmt"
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

// InspectResponse checks HTTP 200 RCI JSON bodies for embedded NDM error objects or status arrays.
func InspectResponse(body []byte) error {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal(body, &items); err != nil {
			return nil
		}
		for _, item := range items {
			if err := inspectSingleObject(item); err != nil {
				return err
			}
		}
		return nil
	}
	return inspectSingleObject(body)
}

func inspectSingleObject(raw []byte) error {
	var rciResp struct {
		Error   *Error          `json:"error"`
		Message string          `json:"message"`
		Status  json.RawMessage `json:"status"`
	}
	if err := json.Unmarshal(raw, &rciResp); err != nil {
		return nil
	}
	if rciResp.Error != nil {
		return rciResp.Error
	}
	if len(rciResp.Status) > 0 {
		var statusStr string
		if err := json.Unmarshal(rciResp.Status, &statusStr); err == nil {
			if strings.EqualFold(statusStr, "error") {
				return &Error{Status: statusStr, Message: rciResp.Message}
			}
		} else {
			var statusArr []Error
			if err := json.Unmarshal(rciResp.Status, &statusArr); err == nil {
				for i := range statusArr {
					if strings.EqualFold(statusArr[i].Status, "error") {
						return &statusArr[i]
					}
				}
			}
		}
	}
	if strings.EqualFold(rciResp.Message, "error") {
		return &Error{Status: "error", Message: rciResp.Message}
	}
	return nil
}
