// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrDecompressedTooLarge is returned when a compressed vpn:// payload expands past MaxConfigSize.
var ErrDecompressedTooLarge = errors.New("zlib payload exceeds 1MB limit")

// DecompressZlib safely decompresses an Amnezia vpn:// payload with a strict MaxConfigSize cap.
// It handles both raw zlib streams and Amnezia's [4-byte big-endian length prefix] + [zlib stream].
func DecompressZlib(data []byte) ([]byte, error) {
	if len(data) < 2 {
		return nil, io.ErrUnexpectedEOF
	}

	start := 0
	if !isValidZlibHeader(data) && len(data) >= 6 && isValidZlibHeader(data[4:]) {
		start = 4
	}

	zr, err := zlib.NewReader(bytes.NewReader(data[start:]))
	if err != nil {
		return nil, fmt.Errorf("zlib reader init failed: %w", err)
	}
	defer func() {
		_ = zr.Close()
	}()

	var out bytes.Buffer
	if _, err := io.Copy(&out, io.LimitReader(zr, MaxConfigSize+1)); err != nil {
		return nil, fmt.Errorf("zlib copy failed: %w", err)
	}
	if out.Len() > MaxConfigSize {
		return nil, ErrDecompressedTooLarge
	}

	return out.Bytes(), nil
}

// isValidZlibHeader verifies RFC 1950 CMF/FLG magic bytes and header checksum (mod 31 == 0).
func isValidZlibHeader(b []byte) bool {
	if len(b) < 2 {
		return false
	}
	cmf, flg := b[0], b[1]
	// Compression method must be deflate (8) and CINFO <= 7.
	if (cmf&0x0F) != 8 || (cmf>>4) > 7 {
		return false
	}
	return (uint16(cmf)<<8|uint16(flg))%31 == 0
}

// ParseRange splits a range string "min-max" into []string{"min", "max"}.
// Single values without a dash are returned as string.
// Malformed multi-dash strings are kept as-is so strict validation rejects them.
func ParseRange(val string) any {
	val = strings.TrimSpace(val)
	if strings.Contains(val, "-") {
		parts := strings.Split(val, "-")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	}
	return val
}
