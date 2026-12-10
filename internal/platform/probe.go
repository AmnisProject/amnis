// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"bufio"
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// FS is a minimal interface for filesystem operations to allow mocking in tests.
type FS interface {
	ReadFile(name string) ([]byte, error)
	Stat(name string) (fs.FileInfo, error)
	ReadDir(name string) ([]fs.DirEntry, error)
}

// OsFS implements FS using the native 'os' package.
type OsFS struct{}

// Unknown is the default value for undiscovered properties.
const Unknown = "unknown"

// ReadFile wraps os.ReadFile.
func (OsFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }

// Stat wraps os.Stat.
func (OsFS) Stat(name string) (fs.FileInfo, error) { return os.Stat(name) }

// ReadDir wraps os.ReadDir.
func (OsFS) ReadDir(name string) ([]fs.DirEntry, error) { return os.ReadDir(name) }

// SystemCapabilities represents the actual hardware features important for Amnis logic.
type SystemCapabilities struct {
	BBR       bool            `json:"bbr"`       // TCP BBR (v1) support
	Flowtable bool            `json:"flowtable"` // Nftables Flowtable offload support
	PPE       bool            `json:"ppe"`       // MediaTek PPE engine availability
	PPEType   string          `json:"ppe_type"`  // Type: HWNAT (Legacy) or PPE (Modern)
	WED       bool            `json:"wed"`       // Wireless Ethernet Dispatcher (Filogic)
	CPU       map[string]bool `json:"cpu_features"`
}

// Prober provides methods for system discovery.
type Prober struct {
	fs  FS
	log *logger.Logger
}

// NewProber creates a new system prober using the native filesystem.
func NewProber(l *logger.Logger) *Prober {
	return &Prober{
		fs:  OsFS{},
		log: l.WithComponent("sys-probe"),
	}
}

// NewCustomProber creates a new prober with a custom filesystem (for testing).
func NewCustomProber(fs FS, l *logger.Logger) *Prober {
	return &Prober{
		fs:  fs,
		log: l.WithComponent("sys-probe"),
	}
}

// GetKernelVersion reads /proc/sys/kernel/osrelease.
func (p *Prober) GetKernelVersion() (string, error) {
	data, err := p.fs.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		p.log.Warn("failed to read kernel version",
			slog.String("op", "probe"),
			slog.Any("error", err))
		return Unknown, err
	}
	return strings.TrimSpace(string(data)), nil
}

// GetHostname returns the system hostname.
func (p *Prober) GetHostname() (string, error) {
	host, err := os.Hostname()
	if err != nil {
		p.log.Warn("failed to get hostname",
			slog.String("op", "probe"),
			slog.Any("error", err))
		return Unknown, nil
	}
	return host, nil
}

// GetPPEStatus detects MediaTek PPE engine availability.
func (p *Prober) GetPPEStatus() (found bool, ppeType string) {
	p.log.Debug("checking for MediaTek PPE/HWNAT engine", slog.String("op", "probe"))
	// 1. Check /proc/ppe (Modern MTK SDK / Filogic)
	if _, err := p.fs.Stat("/proc/ppe"); err == nil {
		p.log.Info("hardware acceleration engine detected",
			slog.String("op", "probe"),
			slog.String("mode", "PPE"))
		return true, "PPE"
	}
	// 2. Check /proc/net/hwnat (Legacy MTK SDK / MT7621)
	if _, err := p.fs.Stat("/proc/net/hwnat"); err == nil {
		p.log.Info("hardware acceleration engine detected",
			slog.String("op", "probe"),
			slog.String("mode", "HWNAT"))
		return true, "HWNAT"
	}
	p.log.Debug("hardware acceleration engine not found", slog.String("op", "probe"))
	return false, ""
}

// GetWEDStatus detects Wireless Ethernet Dispatcher status via debugfs.
func (p *Prober) GetWEDStatus() bool {
	p.log.Debug("checking for Filogic WED support", slog.String("op", "probe"))
	// Status file is usually in ppe0 debugfs directory
	if _, err := p.fs.Stat("/sys/kernel/debug/ppe0/wed_status"); err == nil {
		p.log.Info("Filogic WED support detected", slog.String("op", "probe"))
		return true
	}
	return false
}

// GetCPUFeatures parses /proc/cpuinfo for instruction sets (AES, NEON, FPU).
func (p *Prober) GetCPUFeatures() map[string]bool {
	features := make(map[string]bool)
	data, err := p.fs.ReadFile("/proc/cpuinfo")
	if err != nil {
		p.log.Warn("failed to read cpuinfo",
			slog.String("op", "probe"),
			slog.Any("error", err))
		return features
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		// "Features" for ARM, "ase" or flags for MIPS
		if strings.HasPrefix(line, "Features") || strings.HasPrefix(line, "ase") || strings.HasPrefix(line, "Options") {
			parts := strings.Split(line, ":")
			if len(parts) > 1 {
				for _, f := range strings.Fields(parts[1]) {
					features[f] = true
				}
			}
		}
	}
	p.log.Debug("cpu features extracted",
		slog.String("op", "probe"),
		slog.Int("bytes", len(features)))
	return features
}

// RunFullProbe executes realistic discovery checks for Keenetic environments.
func (p *Prober) RunFullProbe() SystemCapabilities {
	p.log.Info("starting full system capabilities discovery", slog.String("op", "probe"))

	caps := SystemCapabilities{
		CPU: p.GetCPUFeatures(),
	}

	// 1. Detect BBR (v1)
	if data, err := p.fs.ReadFile("/proc/sys/net/ipv4/tcp_available_congestion_control"); err == nil {
		if strings.Contains(string(data), "bbr") {
			p.log.Info("TCP BBR (v1) support detected", slog.String("op", "probe"))
			caps.BBR = true
		}
	}

	// 2. Detect Nftables Flowtable offload support
	if _, err := p.fs.Stat("/proc/net/netfilter/nf_flowtable"); err == nil {
		p.log.Info("Nftables Flowtable offload detected", slog.String("op", "probe"))
		caps.Flowtable = true
	}

	// 3. PPE & WED Discovery
	caps.PPE, caps.PPEType = p.GetPPEStatus()
	caps.WED = p.GetWEDStatus()

	return caps
}
