// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"

	"golang.org/x/net/idna"
)

// DefaultScannerBuffer is the initial buffer for scanning lines (64 KB).
const DefaultScannerBuffer = 64 * 1024

// DefaultMaxLineLength is the maximum allowed length for a single line (1 MB).
const DefaultMaxLineLength = 1024 * 1024

type streamNormalizer struct {
	profile *idna.Profile
}

// NewNormalizer creates a multi-format stream normalizer (domains, CIDR, hosts, AdBlock).
func NewNormalizer() Normalizer {
	return &streamNormalizer{
		profile: idna.Lookup,
	}
}

// Normalize processes r line-by-line and emits cleaned domains and CIDRs to callback.
func (n *streamNormalizer) Normalize(ctx context.Context, r io.Reader, callback func(string, ContentType)) error {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, DefaultScannerBuffer)
	scanner.Buffer(buf, DefaultMaxLineLength)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		content, contentType := n.processLine(scanner.Text())
		if contentType != TypeComment && contentType != TypeUnknown && content != "" {
			callback(content, contentType)
		}
	}

	return scanner.Err()
}

func (n *streamNormalizer) processLine(line string) (string, ContentType) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") ||
		strings.HasPrefix(line, "//") || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "@@") {
		return "", TypeComment
	}

	// 1. AdBlock syntax (||domain.com^)
	if strings.HasPrefix(line, "||") && strings.HasSuffix(line, "^") {
		domain := strings.TrimSuffix(strings.TrimPrefix(line, "||"), "^")
		if cleaned := n.cleanDomain(domain); cleaned != "" {
			return cleaned, TypeAdBlock
		}
		return "", TypeUnknown
	}

	// 1b. dnsmasq / ipset syntax (address=/domain.com/... or ipset=/domain.com/... or server=/domain.com/...)
	if dom, ok := parseDnsmasqLine(line); ok {
		if cleaned := n.cleanDomain(dom); cleaned != "" {
			return cleaned, TypeDomain
		}
		return "", TypeUnknown
	}

	// 1c. v2fly / geosite / Clash rule prefixes (domain:, full:, domain-suffix:, ip-cidr:)
	if val, ctype, ok := n.parseRulePrefixLine(line); ok {
		return val, ctype
	}

	// 1d. JSON object lines (e.g. Amnezia / community JSON: {"hostname": "example.com"})
	if dom, ok := parseJSONHostnameLine(line); ok {
		if ip, ipNet, err := net.ParseCIDR(dom); err == nil && ip.To4() != nil {
			return ipNet.String(), TypeCIDR
		}
		if ip := net.ParseIP(dom); ip != nil && ip.To4() != nil {
			return ip.To4().String() + "/32", TypeCIDR
		}
		if cleaned := n.cleanDomain(dom); cleaned != "" {
			return cleaned, TypeDomain
		}
		return "", TypeUnknown
	}

	// Strip trailing inline comments (e.g. "example.com # note").
	if idx := strings.Index(line, " #"); idx > 0 {
		line = strings.TrimSpace(line[:idx])
	}

	// 2. CIDR notation (e.g. 198.51.100.0/24)
	if strings.Contains(line, "/") {
		if ip, ipNet, err := net.ParseCIDR(line); err == nil && ip.To4() != nil {
			return ipNet.String(), TypeCIDR
		}
	}

	// 3. Hosts format or single domain / bare IPv4
	fields := strings.Fields(line)
	var candidate string
	switch {
	case len(fields) >= 2:
		if net.ParseIP(fields[0]) != nil {
			candidate = fields[1]
		} else {
			candidate = fields[0]
		}
	case len(fields) == 1:
		candidate = fields[0]
	default:
		return "", TypeUnknown
	}

	// Bare IPv4 address -> treat as /32 CIDR entry rather than a domain name.
	if ip := net.ParseIP(candidate); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return ip4.String() + "/32", TypeCIDR
		}
		return "", TypeUnknown
	}

	if cleaned := n.cleanDomain(candidate); cleaned != "" {
		return cleaned, TypeDomain
	}
	return "", TypeUnknown
}

func (n *streamNormalizer) cleanDomain(d string) string {
	if idx := strings.Index(d, "://"); idx != -1 {
		d = d[idx+3:]
	}
	d = strings.TrimPrefix(d, "*.")
	if idx := strings.IndexAny(d, ":/"); idx != -1 {
		d = d[:idx]
	}
	d = strings.ToLower(strings.TrimRight(d, "."))
	if d == "" || strings.HasPrefix(d, ".") || strings.Contains(d, "..") || net.ParseIP(d) != nil {
		return ""
	}

	ascii, err := n.profile.ToASCII(d)
	if err != nil {
		return ""
	}
	if strings.HasPrefix(ascii, ".") || strings.HasSuffix(ascii, ".") || strings.Contains(ascii, "..") {
		return ""
	}
	if strings.Contains(ascii, ".") && len(ascii) >= 3 && len(ascii) <= 255 {
		return ascii
	}
	return ""
}
