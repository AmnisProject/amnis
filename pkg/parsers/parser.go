// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"errors"
	"io"
	"log/slog"
	"strings"
)

// MaxConfigSize is the strict 1 MB cap for incoming VPN configuration payloads.
const MaxConfigSize = 1 * 1024 * 1024

func safeLogger(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return log
}

// Parse detects the AmneziaWG 3.1+ format (vpn:// link or INI .conf) and parses it strictly.
// Passing a nil logger is safe and disables logging.
func Parse(input string, log *slog.Logger) (*TransportConfig, error) {
	l := safeLogger(log).With(slog.String("component", "parser"))

	input = strings.TrimSpace(input)
	if input == "" {
		return nil, errors.New("empty configuration")
	}

	if len(input) > MaxConfigSize {
		l.Warn("configuration exceeds 1MB limit", slog.Int("bytes", len(input)))
		return nil, errors.New("configuration exceeds 1MB limit")
	}

	if strings.HasPrefix(input, "vpn://") {
		l.Debug("detected Amnezia VPN format")
		cfg, err := ParseAmneziaVPN(input, log)
		if err == nil {
			cfg.Raw = []byte(input)
		}
		return cfg, err
	}

	if strings.Contains(input, "[Interface]") {
		l.Debug("detected AmneziaWG INI format")
		cfg, err := ParseAWGINI(input, log)
		if err == nil {
			cfg.Raw = []byte(input)
		}
		return cfg, err
	}

	l.Warn("unknown configuration format", slog.Int("bytes", len(input)))
	return nil, errors.New("unknown configuration format")
}
