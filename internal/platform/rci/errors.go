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

// InspectResponse body for internal NDM errors.
// Keenetic often returns 200 OK but with an 'error' object inside.
func InspectResponse(body []byte) error {
	var rciResp struct {
		Error   *Error `json:"error"`
		Message string `json:"message"`
		Status  string `json:"status"`
	}

	if err := json.Unmarshal(body, &rciResp); err != nil {
		// If it's not our expected error structure, it might be valid data.
		return nil
	}

	if rciResp.Error != nil {
		return rciResp.Error
	}

	// Some commands return 'status': 'error' without a full error object
	if strings.EqualFold(rciResp.Status, "error") || strings.EqualFold(rciResp.Message, "error") {
		return &Error{
			Status:  rciResp.Status,
			Message: rciResp.Message,
		}
	}

	return nil
}
