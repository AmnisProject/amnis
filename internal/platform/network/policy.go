package network

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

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
		"/opt",
		"/tmp",
		"/var/run",
	}
	for _, dir := range []string{p.ConfigDir, p.DataDir, p.CacheDir} {
		if dir != "" {
			allowed = append(allowed, dir)
		}
	}
	return &TrustPolicy{
		AllowedDomains: []string{
			"github.com",
			"raw.githubusercontent.com",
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
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

// ValidatePath prevents directory traversal, prefix bypasses (/opt_evil), and symlink escapes.
func (p *TrustPolicy) ValidatePath(path string) error {
	if path == "" || strings.ContainsRune(path, '\x00') {
		return ErrInvalidPath
	}

	// Reject explicit traversal segments.
	for _, seg := range strings.Split(filepath.ToSlash(path), "/") {
		if seg == ".." {
			return ErrInvalidPath
		}
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return ErrInvalidPath
	}
	absPath = filepath.Clean(absPath)

	// Resolve symlinks if the file or its parent exists to prevent symlink escapes.
	resolvedPath := absPath
	if eval, evalErr := filepath.EvalSymlinks(absPath); evalErr == nil {
		resolvedPath = filepath.Clean(eval)
	} else if parentEval, pErr := filepath.EvalSymlinks(filepath.Dir(absPath)); pErr == nil {
		resolvedPath = filepath.Clean(filepath.Join(parentEval, filepath.Base(absPath)))
	}

	if !p.isPathInSandbox(absPath) || !p.isPathInSandbox(resolvedPath) {
		return fmt.Errorf("%w: %s is outside sandbox", ErrInvalidPath, absPath)
	}

	return nil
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
