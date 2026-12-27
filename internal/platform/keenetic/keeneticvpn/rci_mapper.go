// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keeneticvpn

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

const defaultKeepaliveSec = 25

// mapToRCIConfig transforms an AmneziaWG 3.1+ TransportConfig into native Keenetic RCI models.
func (p *NativeProvisioner) mapToRCIConfig(name string, cfg *parsers.TransportConfig) rci.InterfaceConfig {
	mtu := DefaultMTU
	if cfg.MTU > 0 {
		mtu = strconv.Itoa(cfg.MTU)
	}

	rciCfg := rci.InterfaceConfig{
		Name:          name,
		Description:   p.interfaceDescription(cfg),
		SecurityLevel: &rci.InterfaceSecurityLevel{Public: true},
		Up:            true,
		IP: &rci.InterfaceIPConf{
			Global: &rci.InterfaceGlobalConf{Auto: true},
			MTU:    mtu,
			TCP: &rci.InterfaceTCPConf{
				AdjustMSS: &rci.InterfaceMSSConf{PMTU: true},
			},
		},
	}

	if clientAddr := selectFirstIPv4Addr(cfg.Address, cfg.Auth["Address"]); clientAddr != "" {
		rciCfg.IP.Address = []rci.InterfaceAddrEntry{
			{Address: clientAddr, Mask: "255.255.255.255"},
		}
	}

	if cfg.Protocol == parsers.ProtoAWG {
		wg := &rci.WGConfig{
			Peer: []rci.WGPeerConfig{
				{
					Key:      cfg.Auth["PublicKey"],
					Endpoint: &rci.WGEndpoint{Address: cfg.Endpoint},
					AllowIPs: []rci.WGAllowIPConf{{Address: "0.0.0.0", Mask: "0.0.0.0"}},
				},
			},
		}

		if privKey := cfg.Auth["PrivateKey"]; privKey != "" {
			wg.PrivateKey = privKey
		}
		if psk := cfg.Auth["PresharedKey"]; psk != "" {
			wg.Peer[0].PresharedKey = psk
		}
		keepalive := cfg.PersistentKeepalive
		if keepalive <= 0 {
			keepalive = defaultKeepaliveSec
		}
		wg.Peer[0].KeepaliveInterval = &rci.WGKeepalive{Interval: keepalive}

		wg.ASC = p.mapObfuscation(cfg)
		rciCfg.Wireguard = wg
	}
	return rciCfg
}

// mapObfuscation maps AmneziaWG 3.1+ Mode A parameters into the Keenetic RCI ASC structure.
func (p *NativeProvisioner) mapObfuscation(cfg *parsers.TransportConfig) *rci.WGObfuscation {
	asc := &rci.WGObfuscation{
		Jc:   obfsIntPtr(cfg.Obfs, "Jc"),
		Jmin: obfsIntPtr(cfg.Obfs, "Jmin"),
		Jmax: obfsIntPtr(cfg.Obfs, "Jmax"),
		S1:   obfsIntPtr(cfg.Obfs, "S1"),
		S2:   obfsIntPtr(cfg.Obfs, "S2"),
		S3:   obfsIntPtr(cfg.Obfs, "S3"),
		S4:   obfsIntPtr(cfg.Obfs, "S4"),
		H1:   obfsFlexString(cfg.Obfs, "H1"),
		H2:   obfsFlexString(cfg.Obfs, "H2"),
		H3:   obfsFlexString(cfg.Obfs, "H3"),
		H4:   obfsFlexString(cfg.Obfs, "H4"),
		I1:   obfsFlexString(cfg.Obfs, "I1"),
		I2:   obfsFlexString(cfg.Obfs, "I2"),
		I3:   obfsFlexString(cfg.Obfs, "I3"),
		I4:   obfsFlexString(cfg.Obfs, "I4"),
		I5:   obfsFlexString(cfg.Obfs, "I5"),
	}

	hpk := string(obfsFlexString(cfg.Obfs, "HeaderProtectionKey"))
	if hpk != "" {
		asc.HeaderProtectionKey = hpk
	}
	asc.RandomTrailers = obfsBoolIntPtr(cfg.Obfs, "RandomTrailers", hpk != "")
	asc.DisableCookies = obfsBoolIntPtr(cfg.Obfs, "DisableCookies", hpk != "")

	asc.ContentPaddingAdditionStart, asc.ContentPaddingAdditionEnd = obfsIntRange(cfg.Obfs, "ContentPaddingAddition")
	asc.RekeyAfterTimeStart, asc.RekeyAfterTimeEnd = obfsIntRange(cfg.Obfs, "RekeyAfterTime")
	asc.RekeyTimeoutStart, asc.RekeyTimeoutEnd = obfsIntRange(cfg.Obfs, "RekeyTimeout")
	asc.RejectAfterTimeStart, asc.RejectAfterTimeEnd = obfsIntRange(cfg.Obfs, "RejectAfterTime")
	asc.KeepaliveTimeoutStart, asc.KeepaliveTimeoutEnd = obfsIntRange(cfg.Obfs, "KeepaliveTimeout")
	asc.MaxHandshakeAttemptsStart, asc.MaxHandshakeAttemptsEnd = obfsIntRange(cfg.Obfs, "MaxHandshakeAttempts")

	return asc
}

func obfsIntPtr(obfs map[string]any, key string) *int {
	v, ok := obfs[key]
	if !ok || v == nil {
		return nil
	}
	switch val := v.(type) {
	case int:
		return new(val)
	case int64:
		return new(int(val))
	case float64:
		return new(int(val))
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err == nil {
			return new(n)
		}
	case []string:
		if len(val) > 0 {
			if n, err := strconv.Atoi(strings.TrimSpace(val[0])); err == nil {
				return new(n)
			}
		}
	}
	return nil
}

func obfsBoolIntPtr(obfs map[string]any, key string, includeZero bool) *int {
	_, present := obfs[key]
	if !present && !includeZero {
		return nil
	}
	if obfsBool(obfs, key) {
		return new(1)
	}
	return new(0)
}

func obfsFlexString(obfs map[string]any, key string) flex.String {
	v, ok := obfs[key]
	if !ok || v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return flex.String(val)
	case []string:
		if len(val) == 2 {
			return flex.String(val[0] + "-" + val[1])
		}
		if len(val) == 1 {
			return flex.String(val[0])
		}
	}
	return flex.String(fmt.Sprintf("%v", v))
}

func obfsBool(obfs map[string]any, key string) bool {
	s := strings.ToLower(strings.TrimSpace(string(obfsFlexString(obfs, key))))
	return s == "true" || s == "1" || s == "yes" || s == "on"
}

func obfsIntRange(obfs map[string]any, key string) (minVal, maxVal *int) {
	v, ok := obfs[key]
	if !ok || v == nil {
		return nil, nil
	}
	switch val := v.(type) {
	case []string:
		if len(val) == 2 {
			start, err1 := strconv.Atoi(strings.TrimSpace(val[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(val[1]))
			if err1 == nil && err2 == nil {
				return &start, &end
			}
		}
	case string:
		parts := strings.SplitN(val, "-", 2)
		if len(parts) == 2 {
			start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err1 == nil && err2 == nil {
				return &start, &end
			}
		}
		if single, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return &single, &single
		}
	}
	return nil, nil
}

func selectFirstIPv4Addr(addrs []string, fallback string) string {
	candidates := append([]string(nil), addrs...)
	if fallback != "" {
		candidates = append(candidates, fallback)
	}
	for _, raw := range candidates {
		host := strings.TrimSpace(strings.Split(raw, "/")[0])
		if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
			return ip.To4().String()
		}
	}
	return ""
}
