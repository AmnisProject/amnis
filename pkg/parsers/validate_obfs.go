// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"fmt"
	"strconv"
	"strings"
)

func validateObfsFields(obfs map[string]any) error {
	if err := validateJunkAndPadding(obfs); err != nil {
		return err
	}
	if err := validateHeaderRanges(obfs); err != nil {
		return err
	}
	if err := validateModeABools(obfs); err != nil {
		return err
	}
	if err := validateCPSTemplates(obfs); err != nil {
		return err
	}
	return validateModeATimers(obfs)
}

func validateCPSTemplates(obfs map[string]any) error {
	const maxCPSLen = 4096
	for _, key := range []string{"I1", "I2", "I3", "I4", "I5"} {
		v, ok := obfs[key]
		if !ok || v == nil {
			continue
		}
		s := fmt.Sprintf("%v", v)
		if len(s) > maxCPSLen {
			return fmt.Errorf("invalid AWG config: %s exceeds %d bytes", key, maxCPSLen)
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c < 0x20 || c == 0x7f {
				return fmt.Errorf("invalid AWG config: %s contains disallowed control character 0x%02x", key, c)
			}
		}
	}
	return nil
}

func validateJunkAndPadding(obfs map[string]any) error {
	jc, hasJc, err := parseOptUint(obfs, "Jc", 128)
	if err != nil {
		return err
	}
	jmin, hasJmin, err := parseOptUint(obfs, "Jmin", 1280)
	if err != nil {
		return err
	}
	jmax, hasJmax, err := parseOptUint(obfs, "Jmax", 1280)
	if err != nil {
		return err
	}
	if hasJc && jc > 0 && hasJmin && hasJmax && jmin > jmax {
		return fmt.Errorf("invalid AWG config: Jmin (%d) > Jmax (%d)", jmin, jmax)
	}

	s1, hasS1, err := parseOptUint(obfs, "S1", 1132)
	if err != nil {
		return err
	}
	s2, hasS2, err := parseOptUint(obfs, "S2", 1188)
	if err != nil {
		return err
	}
	if _, _, err := parseOptUint(obfs, "S3", 1188); err != nil {
		return err
	}
	if _, _, err := parseOptUint(obfs, "S4", 1188); err != nil {
		return err
	}
	if hasS1 && hasS2 && s1+56 == s2 {
		return fmt.Errorf("invalid AWG config: S1+56 (%d) collides with S2 (%d)", s1+56, s2)
	}
	return nil
}

type uint32Span struct {
	name     string
	min, max uint64
}

func validateHeaderRanges(obfs map[string]any) error {
	spans := make([]uint32Span, 0, 4)
	for _, key := range []string{"H1", "H2", "H3", "H4"} {
		v, ok := obfs[key]
		if !ok || v == nil {
			continue
		}
		lo, hi, err := parseUintRange(key, v, 0, 1<<32-1)
		if err != nil {
			return err
		}
		spans = append(spans, uint32Span{name: key, min: lo, max: hi})
	}
	for i := range spans {
		for j := i + 1; j < len(spans); j++ {
			if spans[i].min <= spans[j].max && spans[j].min <= spans[i].max {
				return fmt.Errorf("invalid AWG config: overlapping header ranges %s and %s", spans[i].name, spans[j].name)
			}
		}
	}
	return nil
}

func validateModeABools(obfs map[string]any) error {
	for _, key := range []string{"RandomTrailers", "DisableCookies"} {
		v, ok := obfs[key]
		if !ok || v == nil {
			continue
		}
		s := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", v)))
		switch s {
		case "true", "false", "1", "0", "yes", "no", "on", "off":
		default:
			return fmt.Errorf("invalid AWG config: %s must be boolean, got %q", key, s)
		}
	}
	return nil
}

func validateModeATimers(obfs map[string]any) error {
	keys := []string{
		"ContentPaddingAddition",
		"RekeyAfterTime",
		"RekeyTimeout",
		"RejectAfterTime",
		"KeepaliveTimeout",
		"MaxHandshakeAttempts",
	}
	for _, key := range keys {
		v, ok := obfs[key]
		if !ok || v == nil {
			continue
		}
		if _, _, err := parseUintRange(key, v, 0, 86400); err != nil {
			return err
		}
	}
	return nil
}

func parseOptUint(obfs map[string]any, key string, maxVal uint64) (val uint64, present bool, err error) {
	v, ok := obfs[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	s := strings.TrimSpace(fmt.Sprintf("%v", v))
	n, parseErr := strconv.ParseUint(s, 10, 64)
	if parseErr != nil || n > maxVal {
		return 0, true, fmt.Errorf("invalid AWG config: %s=%q out of range [0..%d]", key, s, maxVal)
	}
	return n, true, nil
}

func parseUintRange(key string, v any, minVal, maxVal uint64) (lo, hi uint64, err error) {
	switch val := v.(type) {
	case []string:
		if len(val) != 2 {
			return 0, 0, fmt.Errorf("invalid AWG config: %s range must have 2 bounds", key)
		}
		start, err1 := strconv.ParseUint(strings.TrimSpace(val[0]), 10, 64)
		end, err2 := strconv.ParseUint(strings.TrimSpace(val[1]), 10, 64)
		if err1 != nil || err2 != nil || start > end || start < minVal || end > maxVal {
			return 0, 0, fmt.Errorf("invalid AWG config: invalid range %s=%v", key, val)
		}
		return start, end, nil
	case string:
		n, parseErr := strconv.ParseUint(strings.TrimSpace(val), 10, 64)
		if parseErr != nil || n < minVal || n > maxVal {
			return 0, 0, fmt.Errorf("invalid AWG config: invalid value %s=%q", key, val)
		}
		return n, n, nil
	default:
		return 0, 0, fmt.Errorf("invalid AWG config: unsupported type for %s", key)
	}
}
