// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"errors"
	"strings"
	"testing"
)

func TestInspectResponse(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "ValidResponse",
			body:    `{"status": "ok"}`,
			wantErr: false,
		},
		{
			name:    "ErrorObject",
			body:    `{"error": {"code": "123", "message": "something failed", "command": "test"}}`,
			wantErr: true,
			errMsg:  "something failed",
		},
		{
			name:    "StatusError",
			body:    `{"status": "error", "message": "simple error"}`,
			wantErr: true,
			errMsg:  "simple error",
		},
		{
			name:    "NestedWireguardASCStatusError_BUG07",
			body:    `{"description":{"status":[{"status":"message","message":"ok"}]},"wireguard":{"asc":{"status":[{"status":"error","code":"6553612","message":"argument parse error"}]}}}`,
			wantErr: true,
			errMsg:  "wireguard.asc",
		},
		{
			name:    "NestedShowInterfaceStatusUpNoFalsePositive",
			body:    `{"Wireguard0":{"id":"Wireguard0","wireguard":{"status":"up","peer":[{"online":false}]}}}`,
			wantErr: false,
		},
		{
			name:    "InvalidJSON",
			body:    `{invalid}`,
			wantErr: false, // InspectResponse returns nil if JSON is invalid (might be raw data)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := InspectResponse([]byte(tt.body))
			if (err != nil) != tt.wantErr {
				t.Errorf("InspectResponse() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr && !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("expected error containing %q, got %v", tt.errMsg, err)
			}
		})
	}
}

func TestIsSessionBusy(t *testing.T) {
	if !IsSessionBusy(errors.New("session is busy")) {
		t.Error("expected busy for 'session is busy'")
	}
	if IsSessionBusy(nil) {
		t.Error("expected false for nil error")
	}
	if IsSessionBusy(errors.New("other error")) {
		t.Error("expected false for 'other error'")
	}
}
