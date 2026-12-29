// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const maxCollectFileBytes = 4 * 1024 * 1024

var (
	secretLinePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)("password_hash"\s*:\s*)"[^"]*"`),
		regexp.MustCompile(`(?i)("(?:client_priv_key|psk_key|private_key|preshared_key|header_protection_key|wpa[-_]?psk)"\s*:\s*)"[^"]*"`),
		regexp.MustCompile(`(?i)((?:PrivateKey|PresharedKey|HeaderProtectionKey|private_key|preshared_key|header_protection_key)\s*=\s*)(?:"[^"]*"|'[^']*'|\S+)`),
		regexp.MustCompile(`(?i)((?:password|passwd|secret|token|api_key|wpa[-_]?psk|amnis_sid)\s*[=:]\s*)(?:"[^"]*"|'[^']*'|\S+)`),
		regexp.MustCompile(`(?i)(Authorization:\s*Bearer\s+)\S+`),
		regexp.MustCompile(`(?i)(Cookie:\s*)[^\r\n]+`),
		regexp.MustCompile(`(vpn://)[A-Za-z0-9+/_=-]+`),
	}
	urlCredentialsPattern = regexp.MustCompile(`(https?://)[^/\s:@]+:[^/\s@]+@`)
)

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (lb *limitedBuffer) Write(p []byte) (int, error) {
	avail := lb.limit - lb.buf.Len()
	if avail > 0 {
		if len(p) > avail {
			_, _ = lb.buf.Write(p[:avail])
			lb.truncated = true
		} else {
			_, _ = lb.buf.Write(p)
		}
	} else {
		lb.truncated = true
	}
	return len(p), nil
}

// SanitizeSecrets redacts password hashes and WireGuard/AmneziaWG key material from diagnostic data.
func SanitizeSecrets(raw []byte) []byte {
	out := string(raw)
	for _, re := range secretLinePatterns {
		out = re.ReplaceAllString(out, `${1}"[REDACTED]"`)
	}
	out = urlCredentialsPattern.ReplaceAllString(out, `${1}[REDACTED]@`)
	return []byte(out)
}

// SanitizeAmnisJSON parses amnis.json and scrubs sensitive WebUI credentials while preserving structure.
func SanitizeAmnisJSON(raw []byte) []byte {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SanitizeSecrets(raw)
	}
	if webui, ok := doc["webui"].(map[string]any); ok {
		if h, exists := webui["password_hash"]; exists && fmt.Sprint(h) != "" {
			webui["password_hash"] = "[REDACTED]"
		}
	}
	cleaned, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return SanitizeSecrets(raw)
	}
	return SanitizeSecrets(cleaned)
}

// WriteSanitizedArchive writes a redacted diagnostic .tar.gz bundle to w.
func WriteSanitizedArchive(ctx context.Context, w io.Writer, l *logger.Logger) error {
	if l == nil {
		l = logger.NewDiscard()
	}

	gw := gzip.NewWriter(w)
	tw := tar.NewWriter(gw)

	paths := platform.DefaultPaths()
	filesToCopy := paths.DiagCollectFiles()
	for _, path := range filesToCopy {
		addSanitizedFileToTar(tw, path, l)
	}

	for _, c := range diagCommandsForPlatform(paths.Platform) {
		addCommandOutputToTar(ctx, tw, c.name, c.cmd[0], c.cmd[1:], l)
	}

	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return fmt.Errorf("collect: finalize tar: %w", err)
	}
	if err := gw.Close(); err != nil {
		return fmt.Errorf("collect: finalize gzip: %w", err)
	}
	return nil
}

func addSanitizedFileToTar(tw *tar.Writer, path string, l *logger.Logger) {
	file, err := os.Open(path)
	if err != nil {
		if !os.IsNotExist(err) {
			l.Warn("failed to open file", slog.String(logger.KeyPath, path), slog.Any(logger.KeyError, err))
		}
		return
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return
	}

	limit := min(info.Size(), maxCollectFileBytes)
	data, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		l.Warn("failed to read diagnostic file", slog.String(logger.KeyPath, path), slog.Any(logger.KeyError, err))
		return
	}

	base := filepath.Base(path)
	if strings.HasPrefix(base, "amnis.json") {
		data = SanitizeAmnisJSON(data)
	} else {
		data = SanitizeSecrets(data)
	}

	header := &tar.Header{
		Name:    "files/" + base,
		Size:    int64(len(data)),
		Mode:    0o644,
		ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(header); err != nil {
		l.Warn("failed to write tar header", slog.String(logger.KeyPath, path), slog.Any(logger.KeyError, err))
		return
	}
	_, _ = tw.Write(data)
}

func addCommandOutputToTar(ctx context.Context, tw *tar.Writer, name, cmdName string, args []string, l *logger.Logger) {
	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, cmdName, args...)
	outBuf := &limitedBuffer{limit: maxCollectFileBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf
	err := cmd.Run()
	output := outBuf.buf.Bytes()
	if outBuf.truncated {
		output = append(output, []byte("\n[TRUNCATED: output exceeded 4 MiB limit]\n")...)
	}
	if err != nil {
		l.Warn("diagnostic command failed", slog.String(logger.KeyCommand, cmdName), slog.Any(logger.KeyError, err))
		output = append(output, []byte(fmt.Sprintf("\nCommand failed: %v\n", err))...)
	}
	output = SanitizeSecrets(output)

	header := &tar.Header{
		Name:    "commands/" + name,
		Size:    int64(len(output)),
		Mode:    0o644,
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(header); err != nil {
		return
	}
	_, _ = tw.Write(output)
}

type diagCommand struct {
	name string
	cmd  []string
}

func diagCommandsForPlatform(platformName string) []diagCommand {
	if platformName == "openwrt" {
		return []diagCommand{
			{"nft-amnis.txt", []string{"nft", "list", "table", "inet", "amnis"}},
			{"ip-rule.txt", []string{"ip", "rule"}},
			{"ip-route.txt", []string{"ip", "route", "show", "table", "100"}},
			{"ip-a.txt", []string{"ip", "a"}},
			{"ubus-board.txt", []string{"ubus", "call", "system", "board"}},
			{"logread.txt", []string{"logread"}},
		}
	}
	return []diagCommand{
		{"ipset.txt", []string{"ipset", "list", config.DefaultIPSetName}},
		{"iptables-save.txt", []string{"iptables-save"}},
		{"ip-rule.txt", []string{"ip", "rule"}},
		{"ip-route.txt", []string{"ip", "route", "show", "table", "100"}},
		{"ip-a.txt", []string{"ip", "a"}},
		{"logread.txt", []string{"logread"}},
	}
}
