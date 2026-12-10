// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import "github.com/AmnisProject/amnis/internal/platform/rci/flex"

// IPPolicyStatus represents a Keenetic PBR policy returned by /rci/show/ip/policy.
type IPPolicyStatus struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Default     flex.Bool        `json:"default,omitempty"`
	Mark        string           `json:"mark,omitempty"`
	Table4      int              `json:"table4,omitempty"`
	Permit      []IPPolicyPermit `json:"permit,omitempty"`
	Auto        flex.Bool        `json:"auto,omitempty"`
}

// IPPolicyPermit represents an interface binding within an IP policy.
type IPPolicyPermit struct {
	Interface string `json:"interface,omitempty"`
	No        bool   `json:"no,omitempty"`
}
