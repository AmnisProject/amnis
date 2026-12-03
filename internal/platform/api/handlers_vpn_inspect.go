package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

type vpnCapabilities struct {
	NativeSupported    bool   `json:"native_supported"`
	UserspaceAvailable bool   `json:"userspace_available"`
	OSRelease          string `json:"os_release"`
	AWGMode            string `json:"awg_mode"`
}

// vpnProfileDetails exposes non-secret transport, routing, and AWG 3.1+ obfuscation parameters.
type vpnProfileDetails struct {
	Iface            string            `json:"iface,omitempty"`
	Address          string            `json:"address,omitempty"`
	MTU              int               `json:"mtu,omitempty"`
	Keepalive        int               `json:"keepalive,omitempty"`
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
	caps := vpnCapabilities{}
	if _, err := os.Stat(platform.DefaultPaths().AWGBin); err == nil {
		caps.UserspaceAvailable = true
	}
	if s.deps.RCI != nil {
		vCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ver, err := s.deps.RCI.GetVersion(vCtx)
		cancel()
		if err == nil && ver != nil {
			osLabel := strings.TrimSpace(ver.Title)
			if osLabel == "" {
				osLabel = strings.TrimSpace(ver.Release)
			}
			caps.OSRelease = osLabel
			if keenetic.IsNativeAWG31Supported(ver.Release, ver.Title) {
				caps.NativeSupported = true
				caps.AWGMode = "native-3.1"
			} else {
				caps.AWGMode = "userspace-3.1"
			}
		}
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

func inspectSystemInterface(iface *rci.InterfaceStatus, routeID uint32) (endpoint string, details *vpnProfileDetails) {
	if iface == nil {
		return "SYSTEM", nil
	}
	pol := config.ResolveRoutePolicy(routeID)
	connected := iface.Link.Value() && iface.Connected.Value()
	d := &vpnProfileDetails{
		Iface:      fmt.Sprintf("nwg%d", iface.Index),
		Address:    strings.TrimSpace(iface.Address),
		MTU:        iface.MTU,
		Connected:  &connected,
		ObfsParams: make(map[string]string),
		TableID:    pol.TableID,
		Fwmark:     fmt.Sprintf("0x%x", pol.Fwmark),
	}
	endpoint = "SYSTEM"
	if iface.Wireguard != nil {
		d.PublicKeyShort = shortKeyFingerprint(iface.Wireguard.PublicKey)
		if len(iface.Wireguard.Peer) > 0 {
			p := &iface.Wireguard.Peer[0]
			if p.RemoteAddress != "" {
				if p.RemotePort > 0 {
					endpoint = fmt.Sprintf("%s:%d", p.RemoteAddress, p.RemotePort)
				} else {
					endpoint = p.RemoteAddress
				}
			}
			if p.RXBytes > 0 {
				d.RxBytes = uint64(p.RXBytes)
			}
			if p.TXBytes > 0 {
				d.TxBytes = uint64(p.TXBytes)
			}
			if p.LastHandshake > 0 {
				if p.LastHandshake >= 1_000_000_000 {
					d.HandshakeAgeSec = max(0, int(time.Since(time.Unix(int64(p.LastHandshake), 0)).Seconds()))
				} else {
					d.HandshakeAgeSec = p.LastHandshake
				}
			}
		}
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
	if name == "" || name == "." || name == ".." || !strings.HasSuffix(name, ".conf") {
		writeError(w, http.StatusBadRequest, "invalid profile name")
		return
	}
	cfg := s.deps.ConfigMgr.Get()
	for _, c := range cfg.Connections {
		if c.Enabled && c.Profile == name {
			writeError(w, http.StatusConflict, "cannot delete active VPN profile; switch active profile first")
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
