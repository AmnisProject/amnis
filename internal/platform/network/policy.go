// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/platform"
)

var (
	// ErrInsecureProtocol is returned when a non-HTTPS URL is provided.
	ErrInsecureProtocol = errors.New("security: insecure protocol, only HTTPS is allowed")
	// ErrUntrustedDomain is returned when the domain is not in the whitelist.
	ErrUntrustedDomain = errors.New("security: domain is not in the whitelist")
	// ErrSSRFDetected is returned when a local, private, or non-routable IP is used.
	ErrSSRFDetected = errors.New("security: local or private IP addresses are blocked (SSRF protection)")
	// ErrInvalidPath is returned for path traversal attempts or unauthorized directories.
	ErrInvalidPath = errors.New("security: path is invalid or outside allowed directories")
)

// TrustPolicy defines the allowlists for external URLs and local filesystem paths.
type TrustPolicy struct {
	AllowedDomains []string
	AllowedPaths   []string
}

// NewDefaultPolicy creates a policy with standard trusted sources for Amnis.
func NewDefaultPolicy() *TrustPolicy {
	p := platform.DefaultPaths()
	allowed := []string{
		"/tmp",
	}
	for _, dir := range []string{p.ConfigDir, p.DataDir, p.CacheDir, p.VPNProfilesDir} {
		if dir != "" {
			allowed = append(allowed, dir)
		}
	}
	return &TrustPolicy{
		AllowedDomains: []string{
			"github.com",
			"raw.githubusercontent.com",
			"amnisproject.github.io",
			"antifilter.download",
			"antifilter.network",
			"bitbucket.org",
			"gitlab.com",
			"1.1.1.1",
			"8.8.8.8",
			"dns.google",
			"cloudflare-dns.com",
		},
		AllowedPaths: allowed,
	}
}

// ValidateURL ensures the URL is HTTPS, whitelisted, and safe from SSRF.
func (p *TrustPolicy) ValidateURL(u *url.URL) error {
	if u == nil {
		return ErrInsecureProtocol
	}
	if u.Scheme != "https" {
		return ErrInsecureProtocol
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ErrUntrustedDomain
	}

	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) && !p.isDomainAllowed(host) {
			return ErrSSRFDetected
		}
	}

	if !p.isDomainAllowed(host) {
		return fmt.Errorf("%w: %s", ErrUntrustedDomain, host)
	}

	return nil
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Reject "this network" 0.0.0.0/8, RFC 6598 CGNAT (100.64.0.0/10), and reserved 240.0.0.0/4.
		if ip4[0] == 0 || (ip4[0] == 100 && ip4[1]&0xc0 == 64) || ip4[0] >= 240 {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// SafeDialContext resolves hostnames and refuses connections to loopback/private/non-routable IPs
// (mitigating DNS rebinding SSRF) unless the literal host IP is explicitly allowlisted in the policy.
func (p *TrustPolicy) SafeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("security: invalid dial address %q: %w", addr, err)
		}
		if ip := net.ParseIP(host); ip != nil {
			if isBlockedIP(ip) && (p == nil || !p.isDomainAllowed(strings.ToLower(host))) {
				return nil, fmt.Errorf("%w: %s", ErrSSRFDetected, ip.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}

		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var allowed []net.IP
		for _, ipAddr := range ips {
			if isBlockedIP(ipAddr.IP) {
				return nil, fmt.Errorf("%w: %s resolved to %s", ErrSSRFDetected, host, ipAddr.IP.String())
			}
			allowed = append(allowed, ipAddr.IP)
		}
		if len(allowed) == 0 {
			return nil, fmt.Errorf("%w: no usable IP for %s", ErrSSRFDetected, host)
		}
		var lastErr error
		for _, ip := range allowed {
			conn, dErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dErr == nil {
				return conn, nil
			}
			lastErr = dErr
		}
		return nil, lastErr
	}
}

// ValidatePath prevents directory traversal, prefix bypasses (/opt_evil), and symlink escapes.
func (p *TrustPolicy) ValidatePath(path string) error {
	if path == "" || strings.ContainsRune(path, '\x00') {
		return ErrInvalidPath
	}

	// Reject explicit traversal segments.
	for seg := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if seg == ".." {
			return ErrInvalidPath
		}
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return ErrInvalidPath
	}
	absPath = filepath.Clean(absPath)

	// Walk up to the nearest existing ancestor and resolve symlinks to prevent symlink escapes
	// even when nested subdirectories do not yet exist.
	resolvedPath := resolveWithExistingAncestor(absPath)

	if !p.isPathInSandbox(absPath) || !p.isPathInSandbox(resolvedPath) {
		return fmt.Errorf("%w: %s is outside sandbox", ErrInvalidPath, absPath)
	}

	return nil
}

func resolveWithExistingAncestor(absPath string) string {
	cur := absPath
	var tail []string
	for {
		if eval, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, eval)
			for _, seg := range slices.Backward(tail) {
				parts = append(parts, seg)
			}
			return filepath.Clean(filepath.Join(parts...))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return absPath
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func (p *TrustPolicy) isPathInSandbox(candidate string) bool {
	for _, base := range p.AllowedPaths {
		cleanBase := filepath.Clean(base)
		if evalBase, err := filepath.EvalSymlinks(cleanBase); err == nil {
			cleanBase = filepath.Clean(evalBase)
		}
		if candidate == cleanBase || strings.HasPrefix(candidate, cleanBase+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (p *TrustPolicy) isDomainAllowed(host string) bool {
	for _, domain := range p.AllowedDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
