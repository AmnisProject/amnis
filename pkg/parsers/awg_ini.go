// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// ErrLegacyAWGVersion is returned when a WireGuard or AmneziaWG < 3.1 profile is supplied.
var ErrLegacyAWGVersion = errors.New("rejected legacy config (< AWG 3.1): missing HeaderProtectionKey; vulnerable to TSPU DPI fingerprinting (AmneziaWG 3.1+ Mode A required)")

// ParseAWGINI parses AmneziaWG 3.1+ Mode A .conf files and rejects legacy (< 3.1) or malformed profiles.
func ParseAWGINI(input string, log *slog.Logger) (*TransportConfig, error) {
	l := safeLogger(log).With(slog.String("component", "parser-awg"))
	l.Debug("starting AWG INI parsing")

	cfg, err := parseAWGINIRaw(input)
	if err != nil {
		l.Error("failed to read AWG configuration", slog.Any("error", err))
		return nil, fmt.Errorf("error reading config: %w", err)
	}

	if err := validateAWGConfig(cfg); err != nil {
		l.Warn("AWG validation failed", slog.Any("error", err))
		return nil, err
	}

	l.Info("mapped AWG INI configuration",
		slog.String("endpoint", cfg.Endpoint),
		slog.Int("count", len(cfg.Obfs)))

	return cfg, nil
}

func parseAWGINIRaw(input string) (*TransportConfig, error) {
	cfg := NewTransportConfig()

	scanner := bufio.NewScanner(strings.NewReader(input))
	scanner.Buffer(make([]byte, 0, 64*1024), MaxConfigSize)

	var currentSection string
	peerCount := 0

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			currentSection = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if currentSection == "peer" {
				peerCount++
				if peerCount > 1 {
					return nil, errors.New("multiple [Peer] sections are not supported")
				}
			}
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		if !isCPSKey(key) {
			val = stripInlineComment(val)
		}

		switch currentSection {
		case "interface":
			if err := handleAWGInterface(cfg, key, val); err != nil {
				return nil, err
			}
		case "peer":
			if err := handleAWGPeer(cfg, key, val); err != nil {
				return nil, err
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return cfg, nil
}

var awgScalarObfsKeys = map[string]string{
	"jc": "Jc", "jmin": "Jmin", "jmax": "Jmax",
	"s1": "S1", "s2": "S2", "s3": "S3", "s4": "S4",
	"i1": "I1", "i2": "I2", "i3": "I3", "i4": "I4", "i5": "I5",
	"headerprotectionkey":   "HeaderProtectionKey",
	"header-protection-key": "HeaderProtectionKey",
	"randomtrailers":        "RandomTrailers",
	"random-trailers":       "RandomTrailers",
	"disablecookies":        "DisableCookies",
	"disable-cookies":       "DisableCookies",
}

var awgRangeObfsKeys = map[string]string{
	"h1": "H1", "h2": "H2", "h3": "H3", "h4": "H4",
	"contentpaddingaddition":   "ContentPaddingAddition",
	"content-padding-addition": "ContentPaddingAddition",
	"rekeyaftertime":           "RekeyAfterTime",
	"rekey-after-time":         "RekeyAfterTime",
	"rekeytimeout":             "RekeyTimeout",
	"rekey-timeout":            "RekeyTimeout",
	"rejectaftertime":          "RejectAfterTime",
	"reject-after-time":        "RejectAfterTime",
	"keepalivetimeout":         "KeepaliveTimeout",
	"keepalive-timeout":        "KeepaliveTimeout",
	"maxhandshakeattempts":     "MaxHandshakeAttempts",
	"max-handshake-attempts":   "MaxHandshakeAttempts",
}

func handleAWGInterface(cfg *TransportConfig, key, val string) error {
	if val == "" {
		return nil
	}
	switch key {
	case "privatekey":
		cfg.Auth["PrivateKey"] = val
	case "address":
		cfg.Address = appendTrimmedCSV(cfg.Address, val)
	case "dns":
		cfg.DNS = appendTrimmedCSV(cfg.DNS, val)
	case "mtu":
		m, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid MTU %q: %w", val, err)
		}
		cfg.MTU = m
	default:
		if canonical, ok := awgScalarObfsKeys[key]; ok {
			cfg.Obfs[canonical] = val
		} else if canonical, ok := awgRangeObfsKeys[key]; ok {
			cfg.Obfs[canonical] = ParseRange(val)
		}
	}
	return nil
}

func appendTrimmedCSV(dst []string, val string) []string {
	for part := range strings.SplitSeq(val, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			dst = append(dst, trimmed)
		}
	}
	return dst
}

func handleAWGPeer(cfg *TransportConfig, key, val string) error {
	if val == "" {
		return nil
	}
	switch key {
	case "publickey":
		cfg.Auth["PublicKey"] = val
	case "presharedkey":
		cfg.Auth["PresharedKey"] = val
	case "endpoint":
		cfg.Endpoint = val
	case "allowedips":
		cfg.AllowedIPs = appendTrimmedCSV(cfg.AllowedIPs, val)
	case "persistentkeepalive":
		return parsePersistentKeepalive(cfg, val)
	}
	return nil
}

func isCPSKey(key string) bool {
	return key == "i1" || key == "i2" || key == "i3" || key == "i4" || key == "i5"
}

func stripInlineComment(val string) string {
	if idx := strings.IndexAny(val, "#;"); idx >= 0 {
		return strings.TrimSpace(val[:idx])
	}
	return val
}

func parsePersistentKeepalive(cfg *TransportConfig, val string) error {
	if strings.EqualFold(val, "off") {
		cfg.PersistentKeepalive = 0
		cfg.PersistentKeepaliveMax = 0
		return nil
	}
	if loStr, hiStr, isRange := strings.Cut(val, "-"); isRange {
		lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
		hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
		if err1 != nil || err2 != nil || lo < 0 || hi < 0 || lo > 65535 || hi > 65535 || lo > hi {
			return fmt.Errorf("invalid PersistentKeepalive %q", val)
		}
		cfg.PersistentKeepalive = lo
		if hi > lo {
			cfg.PersistentKeepaliveMax = hi
		} else {
			cfg.PersistentKeepaliveMax = 0
		}
		return nil
	}
	v, err := strconv.Atoi(val)
	if err != nil || v < 0 || v > 65535 {
		return fmt.Errorf("invalid PersistentKeepalive %q", val)
	}
	cfg.PersistentKeepalive = v
	cfg.PersistentKeepaliveMax = 0
	return nil
}
