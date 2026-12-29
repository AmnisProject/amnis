// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"net"
	"strings"
)

func parseDnsmasqLine(line string) (string, bool) {
	lower := strings.ToLower(line)
	for _, pref := range []string{"address=/", "ipset=/", "server=/", "nftset=/"} {
		if strings.HasPrefix(lower, pref) {
			rest := line[len(pref):]
			if slash := strings.IndexByte(rest, '/'); slash > 0 {
				return strings.TrimLeft(rest[:slash], "."), true
			}
			return strings.TrimLeft(rest, "."), true
		}
	}
	return "", false
}

func (n *streamNormalizer) parseRulePrefixLine(line string) (string, ContentType, bool) {
	// Strip optional Clash YAML list bullet "- ".
	trimmed := strings.TrimSpace(strings.TrimPrefix(line, "- "))
	trimmed = strings.Trim(trimmed, `"'`)
	lower := strings.ToLower(trimmed)

	// Comma-separated Clash / Surge rules: DOMAIN-SUFFIX,example.com / IP-CIDR,1.2.3.0/24,no-resolve
	if strings.HasPrefix(lower, "domain-suffix,") || strings.HasPrefix(lower, "domain,") {
		parts := strings.Split(trimmed, ",")
		if len(parts) >= 2 {
			if cleaned := n.cleanDomain(strings.TrimSpace(parts[1])); cleaned != "" {
				return cleaned, TypeDomain, true
			}
		}
		return "", TypeUnknown, true
	}
	if strings.HasPrefix(lower, "ip-cidr,") {
		parts := strings.Split(trimmed, ",")
		if len(parts) >= 2 {
			if ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(parts[1])); err == nil && ip.To4() != nil {
				return ipNet.String(), TypeCIDR, true
			}
		}
		return "", TypeUnknown, true
	}

	// Colon-separated v2fly / geosite rules: domain:example.com, full:a.example.com, ip-cidr:1.2.3.0/24
	for _, pref := range []string{"domain:", "full:", "geosite:"} {
		if strings.HasPrefix(lower, pref) {
			val := strings.Fields(trimmed[len(pref):])
			if len(val) > 0 {
				if cleaned := n.cleanDomain(val[0]); cleaned != "" {
					return cleaned, TypeDomain, true
				}
			}
			return "", TypeUnknown, true
		}
	}
	if strings.HasPrefix(lower, "ip-cidr:") {
		val := strings.Fields(trimmed[len("ip-cidr:"):])
		if len(val) > 0 {
			if ip, ipNet, err := net.ParseCIDR(val[0]); err == nil && ip.To4() != nil {
				return ipNet.String(), TypeCIDR, true
			}
		}
		return "", TypeUnknown, true
	}
	return "", TypeUnknown, false
}

func parseJSONHostnameLine(line string) (string, bool) {
	for _, key := range []string{`"hostname"`, `"domain"`, `"ip"`} {
		_, after, ok := strings.Cut(line, key)
		if !ok {
			continue
		}
		rest := after
		colon := strings.IndexByte(rest, ':')
		if colon < 0 {
			continue
		}
		rest = strings.TrimSpace(rest[colon+1:])
		if !strings.HasPrefix(rest, `"`) {
			continue
		}
		rest = rest[1:]
		end := strings.IndexByte(rest, '"')
		if end <= 0 {
			continue
		}
		return rest[:end], true
	}
	return "", false
}

// NormalizeListURL converts GitHub blob UI links to raw.githubusercontent.com URLs.
func NormalizeListURL(raw string) string {
	u := strings.TrimSpace(raw)
	const ghPrefix = "https://github.com/"
	if !strings.HasPrefix(u, ghPrefix) {
		return u
	}
	rest := strings.TrimPrefix(u, ghPrefix)
	parts := strings.Split(rest, "/")
	if len(parts) >= 5 && parts[2] == "blob" {
		return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + strings.Join(parts[3:], "/")
	}
	return u
}
