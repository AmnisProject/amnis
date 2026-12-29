// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
)

const maxLogTailReadBytes = 256 * 1024

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	caps := s.detectVPNCapabilities(r.Context())
	model := ""
	supportsSplitWiFi := caps.Platform == "keenetic"
	if s.deps.Platform != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		info := s.deps.Platform.DeviceInfo(ctx)
		cancel()
		model = strings.TrimSpace(info.Model)
		supportsSplitWiFi = info.SupportsSplitWiFi
	}

	segment := ""
	webuiPort := 9780
	webuiBind := ""
	disableIPv6 := true
	forceDoH := false
	if s.deps.ConfigMgr != nil {
		if cfg := s.deps.ConfigMgr.Get(); cfg != nil {
			segment = cfg.Network.AnchorInterface
			disableIPv6 = cfg.Network.DisableIPv6
			forceDoH = cfg.DNS.ForceDoH
			webuiPort = cfg.WebUI.EffectivePort()
			webuiBind = cfg.WebUI.BindInterface
			if webuiBind == "" {
				webuiBind = segment
			}
		}
	}
	lanAddr, _ := ResolveLANBindAddr(webuiBind, webuiPort)

	xtBackend := ""
	if s.deps.DevTracker != nil {
		xtBackend = s.deps.DevTracker.Snapshot().Backend
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version":             s.deps.Version,
		"license":             platform.LicenseSPDX,
		"source_url":          platform.SourceURL,
		"platform":            caps.Platform,
		"supports_split_wifi": supportsSplitWiFi,
		"model":               model,
		"arch":                runtime.GOARCH,
		"os_release":          caps.OSRelease,
		"awg_mode":            caps.AWGMode,
		"native_supported":    caps.NativeSupported,
		"userspace_available": caps.UserspaceAvailable,
		"segment":             setup.NormalizeBridgeName(segment),
		"webui_addr":          lanAddr,
		"xt_mac_backend":      xtBackend,
		"disable_ipv6":        disableIPv6,
		"force_doh":           forceDoH,
		"pid":                 os.Getpid(),
	})
}

func (s *Server) handleSystemLogs(w http.ResponseWriter, r *http.Request) {
	limit := 120
	if raw := strings.TrimSpace(r.URL.Query().Get("lines")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = min(n, 400)
		}
	}
	levelFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level")))
	if levelFilter == "" {
		levelFilter = "all"
	}

	logPath := platform.DefaultPaths().LogFile
	lines, err := readLogTail(logPath, limit, levelFilter)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"path":  logPath,
			"lines": []string{},
			"note":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":  logPath,
		"lines": lines,
	})
}

func readLogTail(path string, limit int, levelFilter string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	offset := int64(0)
	if size > maxLogTailReadBytes {
		offset = size - maxLogTailReadBytes
	}
	if offset > 0 {
		if _, seekErr := f.Seek(offset, 0); seekErr != nil {
			return nil, seekErr
		}
	}
	buf, err := io.ReadAll(io.LimitReader(f, maxLogTailReadBytes))
	if err != nil {
		return nil, err
	}
	buf = diag.SanitizeSecrets(buf)
	rawLines := strings.Split(string(buf), "\n")
	if offset > 0 && len(rawLines) > 0 {
		// Drop partial leading line after seeking into the middle of the file.
		rawLines = rawLines[1:]
	}

	filtered := make([]string, 0, min(limit, len(rawLines)))
	for _, line := range rawLines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		switch levelFilter {
		case "error":
			if !strings.Contains(t, "level=ERROR") {
				continue
			}
		case "warn":
			if !strings.Contains(t, "level=WARN") && !strings.Contains(t, "level=ERROR") {
				continue
			}
		}
		filtered = append(filtered, t)
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return filtered, nil
}
