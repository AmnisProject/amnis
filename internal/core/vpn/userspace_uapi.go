// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/pkg/parsers"
)

const (
	defaultKeepaliveSec = 25
	uapiIOTimeout       = 3 * time.Second
)

// ensureTunDevice verifies /dev/net/tun and attempts to load tun.ko on KeeneticOS/Entware.
func ensureTunDevice(ctx context.Context) error {
	if _, err := os.Stat("/dev/net/tun"); err == nil {
		return nil
	}
	_ = exec.CommandContext(ctx, "sh", "-c", "insmod /lib/modules/$(uname -r)/tun.ko 2>/dev/null || modprobe tun 2>/dev/null").Run()
	if _, err := os.Stat("/dev/net/tun"); err != nil {
		return fmt.Errorf("vpn-uapi: /dev/net/tun missing after insmod attempt: %w", err)
	}
	return nil
}

// BuildUAPIConfig serializes a TransportConfig into the AmneziaWG 3.1+ UAPI set=1 format.
func BuildUAPIConfig(cfg *parsers.TransportConfig) (string, error) {
	privHex, err := keyToHex(cfg.Auth["PrivateKey"])
	if err != nil {
		return "", fmt.Errorf("vpn-uapi: invalid private key: %w", err)
	}
	pubHex, err := keyToHex(cfg.Auth["PublicKey"])
	if err != nil {
		return "", fmt.Errorf("vpn-uapi: invalid public key: %w", err)
	}

	obfsKeys := []string{
		"Jc", "Jmin", "Jmax", "S1", "S2", "S3", "S4",
		"H1", "H2", "H3", "H4", "I1", "I2", "I3", "I4", "I5",
	}

	var b strings.Builder
	b.WriteString("set=1\nprivate_key=" + privHex + "\n")
	for _, k := range obfsKeys {
		if val := ObfsString(cfg.Obfs, k); val != "" && val != "0" {
			if strings.ContainsAny(val, "\r\n\x00") {
				return "", fmt.Errorf("vpn-uapi: disallowed control characters in %s", k)
			}
			b.WriteString(strings.ToLower(k) + "=" + val + "\n")
		}
	}
	if err := appendAWG31UAPI(&b, cfg.Obfs); err != nil {
		return "", err
	}

	b.WriteString("replace_peers=true\npublic_key=" + pubHex + "\n")
	if psk := strings.TrimSpace(cfg.Auth["PresharedKey"]); psk != "" {
		pskHex, pskErr := keyToHex(psk)
		if pskErr != nil {
			return "", fmt.Errorf("vpn-uapi: invalid preshared key: %w", pskErr)
		}
		b.WriteString("preshared_key=" + pskHex + "\n")
	}
	if cfg.Endpoint != "" {
		resolved, resErr := resolveUAPIEndpoint(cfg.Endpoint)
		if resErr != nil {
			return "", fmt.Errorf("vpn-uapi: invalid endpoint %q: %w", cfg.Endpoint, resErr)
		}
		b.WriteString("endpoint=" + resolved + "\n")
	}

	keepaliveStr := cfg.KeepaliveString()
	if keepaliveStr == "" {
		keepaliveStr = strconv.Itoa(defaultKeepaliveSec)
	}
	b.WriteString("allowed_ip=0.0.0.0/0\n")
	b.WriteString("persistent_keepalive_interval=" + keepaliveStr + "\n\n")
	return b.String(), nil
}

func appendAWG31UAPI(b *strings.Builder, obfs map[string]any) error {
	hpk := strings.TrimSpace(ObfsString(obfs, "HeaderProtectionKey"))
	if hpk == "" {
		return errors.New("vpn-uapi: missing mandatory header_protection_key (AmneziaWG 3.1+ required)")
	}
	if hpkHex, err := keyToHex(hpk); err == nil {
		b.WriteString("header_protection_key=" + hpkHex + "\n")
	} else if len(hpk) == 64 && isValidHex(hpk) {
		b.WriteString("header_protection_key=" + strings.ToLower(hpk) + "\n")
	} else {
		return errors.New("vpn-uapi: invalid header_protection_key (expected 32-byte base64 or 64-char hex)")
	}
	rangeUAPIKeys := []struct{ cfgKey, uapiKey string }{
		{"ContentPaddingAddition", "content_padding_addition"},
		{"RekeyAfterTime", "rekey_after_time"},
		{"RekeyTimeout", "rekey_timeout"},
		{"RejectAfterTime", "reject_after_time"},
		{"KeepaliveTimeout", "keepalive_timeout"},
		{"MaxHandshakeAttempts", "max_handshake_attempts"},
	}
	for _, rk := range rangeUAPIKeys {
		if val := ObfsString(obfs, rk.cfgKey); val != "" {
			if strings.ContainsAny(val, "\r\n\x00") {
				return fmt.Errorf("vpn-uapi: disallowed control characters in %s", rk.cfgKey)
			}
			b.WriteString(rk.uapiKey + "=" + val + "\n")
		}
	}
	if ObfsBool(obfs, "RandomTrailers") {
		b.WriteString("random_trailers=true\n")
	}
	if ObfsBool(obfs, "DisableCookies") {
		b.WriteString("disable_cookies=true\n")
	}
	return nil
}

func resolveUAPIEndpoint(endpoint string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(endpoint))
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); ip != nil {
		return net.JoinHostPort(ip.String(), port), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("failed to resolve host %q: %w", host, err)
	}
	return net.JoinHostPort(ips[0], port), nil
}

func keyToHex(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) != 32 {
		return "", errors.New("expected 32-byte base64 key")
	}
	return hex.EncodeToString(raw), nil
}

func isValidHex(s string) bool { _, err := hex.DecodeString(s); return err == nil }

func hasBinaryMarker(path, needle string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	needleBytes := []byte(needle)
	const chunkSize = 32 * 1024
	buf := make([]byte, chunkSize+len(needleBytes))
	overlap := 0
	for {
		n, readErr := f.Read(buf[overlap:])
		total := overlap + n
		if total > 0 && bytes.Contains(buf[:total], needleBytes) {
			return true
		}
		if readErr != nil {
			return false
		}
		if total >= len(needleBytes) {
			overlap = len(needleBytes) - 1
			copy(buf[:overlap], buf[total-overlap:total])
		} else {
			overlap = total
		}
	}
}

func runUAPI(ctx context.Context, sockPath string, attempts int, payload string) error {
	conn, err := dialUAPISocket(ctx, sockPath, attempts)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	return exchangeUAPI(conn, payload)
}

func sendUAPI(ctx context.Context, sockPath, payload string) error {
	return runUAPI(ctx, sockPath, 20, payload)
}

func probeUAPI(ctx context.Context, sockPath string) error {
	return runUAPI(ctx, sockPath, 1, "get=1\n\n")
}

func dialUAPISocket(ctx context.Context, sockPath string, attempts int) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 500 * time.Millisecond}
	var lastErr error
	for i := range attempts {
		conn, err := dialer.DialContext(ctx, "unix", sockPath)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if i+1 < attempts {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil, fmt.Errorf("vpn-uapi: failed to connect to socket %s: %w", sockPath, lastErr)
}

func exchangeUAPI(conn net.Conn, payload string) error {
	_ = conn.SetDeadline(time.Now().Add(uapiIOTimeout))
	if _, err := io.WriteString(conn, payload); err != nil {
		return fmt.Errorf("vpn-uapi: write failed: %w", err)
	}
	scanner := bufio.NewScanner(conn)
	errno := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			break
		}
		if val, ok := strings.CutPrefix(line, "errno="); ok {
			errno = val
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("vpn-uapi: read response failed: %w", err)
	}
	if errno != "0" {
		return fmt.Errorf("vpn-uapi: daemon returned errno=%q", errno)
	}
	return nil
}
