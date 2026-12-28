// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package catalog

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
)

const maxTotalCIDRBudget = 4096

var allowedCategories = map[string]bool{
	"ai":         true,
	"dev":        true,
	"media":      true,
	"messengers": true,
	"social":     true,
	"gaming":     true,
	"bypass":     true,
	"community":  true,
	"custom":     true,
}

// ValidateCatalog audits catalog metadata and every embedded built-in list for
// syntax errors, duplicates, TLD accidents, invalid/private CIDRs, and bypass conflicts.
func ValidateCatalog(c *Catalog) []string {
	var issues []string
	if c == nil {
		return []string{"catalog is nil"}
	}
	if c.Version < 1 {
		issues = append(issues, fmt.Sprintf("invalid catalog version %d", c.Version))
	}

	seenIDs := make(map[string]bool, len(c.Lists))
	unlockDomains := make(map[string]string)
	bypassDomains := make(map[string]string)
	totalCIDRs := 0

	for i := range c.Lists {
		e := &c.Lists[i]
		if e.ID == "" {
			issues = append(issues, "catalog entry has empty id")
			continue
		}
		if seenIDs[e.ID] {
			issues = append(issues, fmt.Sprintf("duplicate catalog id %q", e.ID))
		}
		seenIDs[e.ID] = true

		if !allowedCategories[e.Category] {
			issues = append(issues, fmt.Sprintf("%s: unknown category %q", e.ID, e.Category))
		}
		if e.RouteID > 16 {
			issues = append(issues, fmt.Sprintf("%s: route_id %d exceeds max 16", e.ID, e.RouteID))
		}
		if e.EffectiveSource() == "" {
			issues = append(issues, e.ID+": missing both local_path and url")
		}
		if e.LocalPath != "" && strings.Contains(filepath.Dir(e.LocalPath), "/lists") {
			issues = append(issues, fmt.Sprintf("%s: local_path %q must be flat under ConfigDir (no /lists/ subdir)", e.ID, e.LocalPath))
		}

		if e.Kind != KindBuiltin {
			continue
		}
		raw, err := c.ReadBuiltin(e.ID)
		if err != nil {
			issues = append(issues, err.Error())
			continue
		}
		listIssues, cidrs := validateBuiltinContent(e, string(raw), unlockDomains, bypassDomains)
		issues = append(issues, listIssues...)
		totalCIDRs += cidrs
	}

	for domain, bypassList := range bypassDomains {
		if unlockList, conflict := unlockDomains[domain]; conflict {
			issues = append(issues, fmt.Sprintf("domain %q conflicts between unlock list %q and bypass list %q", domain, unlockList, bypassList))
		}
	}
	for unlockDomain, unlockList := range unlockDomains {
		for rest := unlockDomain; strings.Contains(rest, "."); {
			_, after, ok := strings.Cut(rest, ".")
			if !ok {
				break
			}
			if bypassList, conflict := bypassDomains[after]; conflict {
				issues = append(issues, fmt.Sprintf("unlock subdomain %q (%s) conflicts with bypass parent %q (%s)", unlockDomain, unlockList, after, bypassList))
				break
			}
			rest = after
		}
	}
	if totalCIDRs > maxTotalCIDRBudget {
		issues = append(issues, fmt.Sprintf("total built-in CIDR count %d exceeds budget %d", totalCIDRs, maxTotalCIDRBudget))
	}
	return issues
}

func validateBuiltinContent(
	e *Entry,
	content string,
	unlockDomains, bypassDomains map[string]string,
) (issues []string, cidrCount int) {
	seenInFile := make(map[string]bool)
	entries := 0

	for lineNo, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		entry := strings.ToLower(line)
		if entry == "" {
			continue
		}
		entries++

		if seenInFile[entry] {
			issues = append(issues, fmt.Sprintf("%s:%d: duplicate entry %q", e.File, lineNo+1, entry))
			continue
		}
		seenInFile[entry] = true

		if strings.Contains(entry, "/") {
			if err := validatePublicIPv4CIDR(entry); err != nil {
				issues = append(issues, fmt.Sprintf("%s:%d: %v", e.File, lineNo+1, err))
			} else {
				cidrCount++
			}
			continue
		}
		if err := validateDomainEntry(entry); err != nil {
			issues = append(issues, fmt.Sprintf("%s:%d: %v", e.File, lineNo+1, err))
			continue
		}
		if e.RouteID == 0 {
			bypassDomains[entry] = e.ID
		} else {
			unlockDomains[entry] = e.ID
		}
	}

	if entries == 0 {
		issues = append(issues, e.File+": built-in list has zero entries")
	}
	return issues, cidrCount
}

func validatePublicIPv4CIDR(raw string) error {
	pfx, err := netip.ParsePrefix(raw)
	if err != nil {
		return fmt.Errorf("invalid CIDR %q: %w", raw, err)
	}
	if !pfx.Addr().Is4() {
		return fmt.Errorf("non-IPv4 CIDR %q is not supported in hash:net IPv4 ipset", raw)
	}
	addr := pfx.Addr()
	if addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return fmt.Errorf("non-public CIDR %q prohibited in built-in unlock list", raw)
	}
	return nil
}

func validateDomainEntry(d string) error {
	if strings.ContainsAny(d, " \t\r\n/\\;|&$*?[]") {
		return fmt.Errorf("invalid characters in domain %q", d)
	}
	if strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") || strings.Contains(d, "..") {
		return fmt.Errorf("malformed domain %q", d)
	}
	parts := strings.Split(d, ".")
	if len(parts) < 2 {
		return fmt.Errorf("bare TLD or single-label domain %q is prohibited", d)
	}
	for _, label := range parts {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return fmt.Errorf("invalid DNS label %q in %q", label, d)
		}
	}
	return nil
}
