// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package sysctx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// SystemContext represents the discovered hardware and KeeneticOS identity of the router.
type SystemContext struct {
	log           *logger.Logger              `json:"-"`
	Registry      *rci.InterfaceRegistry      `json:"-"`
	KernelVersion string                      `json:"kernel_version"`
	Hostname      string                      `json:"hostname"`
	Model         string                      `json:"model"`
	HWID          string                      `json:"hw_id"`
	OSVersion     string                      `json:"os_version"`
	Arch          string                      `json:"arch"`
	Manufacturer  string                      `json:"manufacturer"`
	Features      map[string]bool             `json:"features"`
	Components    map[string]bool             `json:"components"`
	Capabilities  platform.SystemCapabilities `json:"capabilities"`
	RawVersion    *rci.ShowVersionResponse    `json:"raw_version,omitempty"`
}

var (
	mu       sync.RWMutex
	instance *SystemContext
)

// Init performs router discovery via local probes and RCI.
// Unlike sync.Once, transient RCI errors do NOT permanently poison initialization.
func Init(ctx context.Context, client rci.KeeneticClient, l *logger.Logger) error {
	mu.Lock()
	defer mu.Unlock()

	if instance != nil {
		return nil
	}

	sc := &SystemContext{
		log:        l.WithComponent("sysctx"),
		Features:   make(map[string]bool),
		Components: make(map[string]bool),
	}

	sc.log.Info("starting unified bootstrap sequence", slog.String(logger.KeyOp, logger.OpBootstrap))

	prober := platform.NewProber(l)
	sc.KernelVersion, _ = prober.GetKernelVersion()
	sc.Hostname, _ = prober.GetHostname()
	sc.Capabilities = prober.RunFullProbe()

	ver, err := client.GetVersion(ctx)
	if err != nil {
		return fmt.Errorf("sysctx: RCI identification failed: %w", err)
	}

	sc.RawVersion = ver
	sc.Model = ver.Model
	sc.HWID = ver.HWID
	sc.OSVersion = ver.Release
	if sc.OSVersion == "" {
		sc.OSVersion = string(ver.NDM)
	}
	sc.Arch = ver.Arch
	sc.Manufacturer = ver.Manufacturer

	for _, f := range strings.Split(ver.NDW.Features, ",") {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			sc.Features[trimmed] = true
		}
	}
	for _, c := range strings.Split(ver.NDW.Components, ",") {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			sc.Components[trimmed] = true
		}
	}
	if sc.Features["hwnat"] || sc.Features["ppe"] || sc.Components["ppe"] {
		sc.Capabilities.PPE = true
	}

	sc.Registry = rci.NewInterfaceRegistry(client)
	sc.log.Info("system bootstrap complete",
		slog.String(logger.KeyModel, sc.Model),
		slog.String(logger.KeyArch, sc.Arch),
		slog.String(logger.KeyOS, sc.OSVersion))

	instance = sc
	return nil
}

// Reset clears the cached SystemContext (for tests).
func Reset() {
	mu.Lock()
	instance = nil
	mu.Unlock()
}

// Get returns the initialized singleton instance, or nil if Init has not succeeded yet.
func Get() *SystemContext {
	mu.RLock()
	defer mu.RUnlock()
	return instance
}

// SaveDebug persists the current context state to a JSON file with 0640 permissions.
func (s *SystemContext) SaveDebug(filename string) error {
	if s == nil {
		return errors.New("sysctx: not initialized")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("sysctx: failed to marshal debug info: %w", err)
	}
	return os.WriteFile(filename, data, 0o640)
}

// RenderTable outputs a human-readable summary of the discovered router identity.
func (s *SystemContext) RenderTable() {
	if s == nil {
		return
	}
	fmt.Printf("[+] System Identity: %s (%s)\n", s.Model, s.HWID)
	fmt.Printf("[+] KeeneticOS: %s (Arch: %s)\n", s.OSVersion, s.Arch)
	fmt.Printf("[+] Kernel Version: %s\n", s.KernelVersion)
	fmt.Printf("[+] Hostname: %s\n", s.Hostname)

	if s.Registry != nil {
		wans := s.Registry.GetWANs()
		wanNames := make([]string, 0, len(wans))
		for i := range wans {
			wanNames = append(wanNames, wans[i].ID)
		}
		if len(wanNames) > 0 {
			fmt.Printf("[+] Active WAN: %s\n", strings.Join(wanNames, ", "))
		}

		wgTunnels := s.Registry.FindByTrait("Wireguard")
		if len(wgTunnels) > 0 {
			tgNames := make([]string, 0, len(wgTunnels))
			for i := range wgTunnels {
				t := wgTunnels[i]
				status := "DOWN"
				if t.Connected.Value() {
					status = "UP"
				}
				tgNames = append(tgNames, fmt.Sprintf("%s (%s)", t.ID, status))
			}
			fmt.Printf("[+] Available Tunnels: %s\n", strings.Join(tgNames, ", "))
		}
	}

	critical := []string{"ppe", "hwnat", "wireguard", "wifi6"}
	found := make([]string, 0, len(critical))
	for _, f := range critical {
		if s.Features[f] {
			found = append(found, f)
		}
	}
	if len(found) > 0 {
		fmt.Printf("[+] Traits: %s\n", strings.Join(found, ", "))
	}
}

// HasComponent returns true if the specified KeeneticOS software component is installed.
func (s *SystemContext) HasComponent(name string) bool {
	return s != nil && s.Components[name]
}

// HasDOH returns true if the 'dns-https' component is installed.
func (s *SystemContext) HasDOH() bool {
	return s.HasComponent("dns-https")
}

// HasWireguard returns true if the 'wireguard' component is installed.
func (s *SystemContext) HasWireguard() bool {
	return s.HasComponent("wireguard")
}
