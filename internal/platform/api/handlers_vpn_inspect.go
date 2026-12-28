// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/diag"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type vpnCapabilities struct {
	Platform           string `json:"platform,omitempty"`
	NativeSupported    bool   `json:"native_supported"`
	UserspaceAvailable bool   `json:"userspace_available"`
	OSRelease          string `json:"os_release"`
	AWGMode            string `json:"awg_mode"`
}

// vpnProfileDetails exposes non-secret transport, routing, and AWG 3.1+ obfuscation parameters.
type vpnProfileDetails struct {
	Description      string            `json:"description,omitempty"`
	Iface            string            `json:"iface,omitempty"`
	Address          string            `json:"address,omitempty"`
	MTU              int               `json:"mtu,omitempty"`
	Keepalive        int               `json:"keepalive,omitempty"`
	KeepaliveRange   string            `json:"keepalive_range,omitempty"`
	PublicKeyShort   string            `json:"public_key_short,omitempty"`
	Connected        *bool             `json:"connected,omitempty"`
	HandshakeAgeSec  int               `json:"handshake_age_sec,omitempty"`
	RxBytes          uint64            `json:"rx_bytes,omitempty"`
	TxBytes          uint64            `json:"tx_bytes,omitempty"`
	HeaderProtection bool              `json:"header_protection,omitempty"`
	DisableCookies   bool              `json:"disable_cookies,omitempty"`
	CPSCount         int               `json:"cps_count,omitempty"`
	ObfsParams       map[string]string `json:"obfs_params,omitempty"`
	TableID          int               `json:"table_id,omitempty"`
	Fwmark           string            `json:"fwmark,omitempty"`
}

func (s *Server) detectVPNCapabilities(ctx context.Context) vpnCapabilities {
	caps := vpnCapabilities{Platform: platform.DefaultPaths().Platform}
	if _, err := os.Stat(platform.DefaultPaths().AWGBin); err == nil {
		caps.UserspaceAvailable = true
	}
	if s.deps.Platform != nil {
		vCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		info := s.deps.Platform.DeviceInfo(vCtx)
		cancel()
		if info.Platform != "" {
			caps.Platform = info.Platform
		}
		caps.OSRelease = info.OSRelease
		caps.NativeSupported = info.NativeSupported
		caps.AWGMode = info.AWGMode
	}
	if caps.AWGMode == "" {
		if caps.UserspaceAvailable {
			caps.AWGMode = "userspace-3.1"
		} else {
			caps.AWGMode = "auto"
		}
	}
	return caps
}

func inspectStoreProfile(raw []byte, routeID uint32) *vpnProfileDetails {
	tCfg, err := parsers.Parse(string(raw), nil)
	if err != nil || tCfg == nil {
		return nil
	}
	pol := config.ResolveRoutePolicy(routeID)
	d := &vpnProfileDetails{
		Address:        strings.Join(tCfg.Address, ", "),
		MTU:            tCfg.MTU,
		Keepalive:      tCfg.PersistentKeepalive,
		KeepaliveRange: tCfg.KeepaliveString(),
		PublicKeyShort: shortKeyFingerprint(tCfg.Auth["PublicKey"]),
		ObfsParams:     make(map[string]string),
		TableID:        pol.TableID,
		Fwmark:         fmt.Sprintf("0x%x", pol.Fwmark),
	}
	// Never expose secret keys (PrivateKey, PresharedKey, HeaderProtectionKey value).
	for _, key := range []string{"Jc", "Jmin", "Jmax", "S1", "S2", "S3", "S4", "H1", "H2", "H3", "H4"} {
		if val, ok := tCfg.Obfs[key]; ok {
			if formatted := formatObfsVal(val); formatted != "" {
				d.ObfsParams[key] = formatted
			}
		}
	}
	if hp, ok := tCfg.Obfs["HeaderProtectionKey"]; ok && formatObfsVal(hp) != "" {
		d.HeaderProtection = true
	}
	if dc, ok := tCfg.Obfs["DisableCookies"]; ok {
		s := strings.ToLower(formatObfsVal(dc))
		d.DisableCookies = s == "true" || s == "1" || s == "on"
	}
	for _, cpsKey := range []string{"I1", "I2", "I3", "I4", "I5"} {
		if val, ok := tCfg.Obfs[cpsKey]; ok && formatObfsVal(val) != "" {
			d.CPSCount++
		}
	}
	return d
}

func inspectSystemTunnel(tun *SystemTunnelInfo, routeID uint32) (endpoint string, details *vpnProfileDetails) {
	if tun == nil {
		return "SYSTEM", nil
	}
	pol := config.ResolveRoutePolicy(routeID)
	connected := tun.Connected
	obfs := maps.Clone(tun.ObfsParams)
	if obfs == nil {
		obfs = make(map[string]string)
	}
	d := &vpnProfileDetails{
		Description: tun.Description, Iface: tun.Iface, Address: strings.TrimSpace(tun.Address),
		MTU: tun.MTU, Keepalive: tun.Keepalive, PublicKeyShort: shortKeyFingerprint(tun.PublicKey),
		Connected: &connected, HandshakeAgeSec: tun.HandshakeAgeSec, RxBytes: tun.RxBytes, TxBytes: tun.TxBytes,
		HeaderProtection: tun.HeaderProtection, DisableCookies: tun.DisableCookies, CPSCount: tun.CPSCount,
		ObfsParams: obfs, TableID: pol.TableID, Fwmark: fmt.Sprintf("0x%x", pol.Fwmark),
	}
	if endpoint = strings.TrimSpace(tun.Endpoint); endpoint == "" {
		endpoint = "SYSTEM"
	}
	return endpoint, d
}

func shortKeyFingerprint(key string) string {
	k := strings.TrimSpace(key)
	if len(k) <= 14 {
		return k
	}
	return k[:8] + "…" + k[len(k)-6:]
}

func formatObfsVal(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case []string:
		return strings.Join(val, "-")
	case int:
		return strconv.Itoa(val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
}

func (s *Server) handleVPNProfileDelete(w http.ResponseWriter, r *http.Request) {
	if s.deps.ConfigMgr == nil {
		writeError(w, http.StatusServiceUnavailable, "config manager unavailable")
		return
	}
	name := filepath.Base(strings.TrimSpace(r.PathValue("name")))
	if name == "" || name == "." || name == ".." || (!strings.HasSuffix(name, ".conf") && !strings.HasSuffix(name, ".vpn")) {
		writeError(w, http.StatusBadRequest, "invalid profile name")
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	if cfg == nil {
		writeError(w, http.StatusServiceUnavailable, "config unavailable")
		return
	}
	for _, c := range cfg.Connections {
		if c.Enabled && c.Profile == name {
			writeError(w, http.StatusConflict, "cannot delete active VPN profile; switch active profile first")
			return
		}
		if c.Failover != nil && c.Failover.Enabled && c.Failover.BackupProfile == name {
			writeError(w, http.StatusConflict, "cannot delete failover backup VPN profile; update failover settings first")
			return
		}
	}
	dir := cfg.Payload.VPNProfilesDir
	if dir == "" {
		writeError(w, http.StatusInternalServerError, "vpn profiles dir not configured")
		return
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "profile not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{jsonKeyStatus: jsonStatusOK, "deleted": name})
}

func (s *Server) handleVPNPing(w http.ResponseWriter, r *http.Request) {
	var cfg *config.AmnisConfig
	if s.deps.ConfigMgr != nil {
		cfg = s.deps.ConfigMgr.Get()
	}
	iface := diag.DetectTunnelIface(cfg)
	ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
	defer cancel()

	report, err := diag.ProbeTunnelLatency(ctx, iface)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) vpnProfileExists(ctx context.Context, profile string) bool {
	if s.deps.VPNStore == nil && s.deps.Platform == nil {
		return true
	}
	if s.deps.VPNStore != nil {
		if _, err := s.deps.VPNStore.Get(profile); err == nil {
			return true
		}
	}
	if s.deps.Platform != nil {
		tCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		tunnels := s.deps.Platform.ListSystemTunnels(tCtx)
		cancel()
		for i := range tunnels {
			if strings.EqualFold(tunnels[i].Name, profile) || strings.EqualFold(tunnels[i].Iface, profile) {
				return true
			}
		}
	}
	return false
}
