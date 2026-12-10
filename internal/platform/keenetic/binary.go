// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// IsNativeAWG31Supported returns true when KeeneticOS is >= 5.2 (supports 31-field RCI .wireguard.asc).
// Uses numeric major.minor parsing instead of fragile lexicographical string comparisons.
func IsNativeAWG31Supported(release, title string) bool {
	for _, candidate := range []string{release, title} {
		major, minor, ok := parseMajorMinor(candidate)
		if !ok {
			continue
		}
		if major > 5 || (major == 5 && minor >= 2) {
			return true
		}
	}
	return false
}

func parseMajorMinor(raw string) (major, minor int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, 0, false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return 0, 0, false
	}
	maj, err1 := strconv.Atoi(strings.TrimLeft(parts[0], "vV"))
	minPart := parts[1]
	cut := 0
	for cut < len(minPart) && minPart[cut] >= '0' && minPart[cut] <= '9' {
		cut++
	}
	if cut == 0 {
		return 0, 0, false
	}
	minVal, err2 := strconv.Atoi(minPart[:cut])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return maj, minVal, true
}

// ProbeUserspaceAWG31 checks whether binPath exists and contains AWG 3.1 Mode A UAPI support
// using a 32 KB streaming scan (avoiding 6-12 MB full-file RAM spikes on MIPS).
func ProbeUserspaceAWG31(binPath string) (mode, summary string, ready bool) {
	found, err := HasBinaryMarker(binPath, []byte("header_protection_key"))
	if err != nil {
		return "missing", "amneziawg-go NOT FOUND (KeeneticOS < 5.2 requires v3.1+)", false
	}
	if found {
		return "userspace-3.1", "amneziawg-go v3.1+ (Userspace Mode A)", true
	}
	return "legacy", "amneziawg-go < 3.1 DETECTED (legacy binary lacks AWG 3.1 Mode A!)", false
}

// HasBinaryMarker scans a file in bounded 32 KB overlapping chunks for needle.
func HasBinaryMarker(path string, needle []byte) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	const chunkSize = 32 * 1024
	overlap := len(needle) - 1
	if overlap < 0 {
		return true, nil
	}
	buf := make([]byte, overlap+chunkSize)
	carry := 0

	for {
		n, readErr := f.Read(buf[carry:])
		if n > 0 {
			window := buf[:carry+n]
			if bytes.Contains(window, needle) {
				return true, nil
			}
			if len(window) >= overlap {
				copy(buf[:overlap], window[len(window)-overlap:])
				carry = overlap
			} else {
				carry = len(window)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return false, nil
		}
		if readErr != nil {
			return false, readErr
		}
	}
}

// CheckPortAvailable verifies that a local UDP port can be bound on loopback.
func CheckPortAvailable(port int) error {
	conn, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("keenetic: udp port %d unavailable: %w", port, err)
	}
	_ = conn.Close()
	return nil
}
