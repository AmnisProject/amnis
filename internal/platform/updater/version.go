// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
)

var releaseVersionPattern = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z]+(\.[0-9A-Za-z]+)*)?$`)

// ValidateReleaseVersion rejects path separators, traversal segments, and non-SemVer tags
// before a version string is interpolated into release download URLs or filenames.
func ValidateReleaseVersion(ver string) error {
	v := strings.TrimSpace(ver)
	if !releaseVersionPattern.MatchString(v) {
		return fmt.Errorf("update: invalid release version %q", ver)
	}
	return nil
}

// ResolveArch maps runtime.GOARCH to GoReleaser archive and checksum suffixes.
func ResolveArch(goarch string) (target, sumSuffix string, err error) {
	switch goarch {
	case "mipsle":
		return "linux_mipsle_softfloat", "mipsle", nil
	case "arm":
		return "linux_armv7", "armv7", nil
	case "arm64":
		return "linux_arm64", "arm64", nil
	case "amd64":
		return "linux_amd64", "amd64", nil
	default:
		return "", "", fmt.Errorf("update: unsupported architecture %s", goarch)
	}
}

// ReleaseAssetNames builds the release tarball and checksum filenames for the given target.
func ReleaseAssetNames(prefix, checksumName, ver, archTarget, checksumSuffix string) (tarName, sumFile string) {
	p := strings.TrimSpace(prefix)
	if p == "" {
		p = "amnis"
	}
	tarName = fmt.Sprintf("%s_%s_%s.tar.gz", p, strings.TrimPrefix(ver, "v"), archTarget)
	sumFile = strings.TrimSpace(checksumName)
	if sumFile == "" {
		sumFile = fmt.Sprintf("checksums-%s.txt", checksumSuffix)
	}
	return tarName, sumFile
}

// IsSameReleaseVersion reports whether cur and target denote the exact same release tag.
func IsSameReleaseVersion(cur, target string) bool {
	c := strings.TrimPrefix(strings.TrimSpace(cur), "v")
	t := strings.TrimPrefix(strings.TrimSpace(target), "v")
	return c != "" && c != "dev" && !strings.Contains(c, "SNAPSHOT") && c == t
}

// IsUpdateAvailable reports whether latest is a newer release than cur.
func IsUpdateAvailable(cur, latest string) bool {
	l := strings.TrimPrefix(strings.TrimSpace(latest), "v")
	if l == "" {
		return false
	}
	if IsSameReleaseVersion(cur, l) {
		return false
	}
	c := strings.TrimPrefix(strings.TrimSpace(cur), "v")
	if c == "" || c == "dev" || strings.Contains(c, "SNAPSHOT") {
		return true
	}
	cmp, ok := compareSemver(c, l)
	if !ok {
		return c != l
	}
	return cmp < 0
}

func compareSemver(a, b string) (int, bool) {
	pa, okA := parseSemverCore(a)
	pb, okB := parseSemverCore(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1, true
		}
		if pa[i] > pb[i] {
			return 1, true
		}
	}
	aBase := strings.SplitN(a, "+", 2)[0]
	bBase := strings.SplitN(b, "+", 2)[0]
	_, aPreStr, aPre := strings.Cut(aBase, "-")
	_, bPreStr, bPre := strings.Cut(bBase, "-")
	switch {
	case aPre && !bPre:
		return -1, true
	case !aPre && bPre:
		return 1, true
	case !aPre && !bPre:
		return 0, true
	default:
		return comparePrerelease(aPreStr, bPreStr), true
	}
}

func comparePrerelease(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		switch {
		case errA == nil && errB == nil:
			if na < nb {
				return -1
			}
			return 1
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			return strings.Compare(pa[i], pb[i])
		}
	}
	if len(pa) < len(pb) {
		return -1
	}
	if len(pa) > len(pb) {
		return 1
	}
	return 0
}

func parseSemverCore(v string) ([3]int, bool) {
	core := strings.SplitN(strings.SplitN(v, "-", 2)[0], "+", 2)[0]
	parts := strings.Split(core, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// DefaultVerifyNewBinary runs `<bin> version` to ensure the binary executes cleanly on this CPU/ABI.
func DefaultVerifyNewBinary(ctx context.Context, binPath string) error {
	vCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(vCtx, binPath, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// DefaultWaitDaemonReady polls the local DNS proxy TCP port until it accepts connections or times out.
func DefaultWaitDaemonReady(ctx context.Context, timeout time.Duration) bool {
	addr := fmt.Sprintf("127.0.0.1:%d", config.DefaultListenPort)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}
