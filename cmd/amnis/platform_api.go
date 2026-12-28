// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

type keeneticPlatformAPI struct {
	client rci.KeeneticClient
}

func newKeeneticPlatformAPI(client rci.KeeneticClient) api.PlatformController {
	if client == nil {
		return nil
	}
	return &keeneticPlatformAPI{client: client}
}

func (k *keeneticPlatformAPI) DeviceInfo(ctx context.Context) api.PlatformDeviceInfo {
	ver, err := k.client.GetVersion(ctx)
	if err != nil || ver == nil {
		return api.PlatformDeviceInfo{Platform: "keenetic", SupportsSplitWiFi: true}
	}
	model := strings.TrimSpace(ver.Model)
	if model == "" {
		model = strings.TrimSpace(ver.Device)
	}
	osLabel := strings.TrimSpace(ver.Title)
	if osLabel == "" {
		osLabel = strings.TrimSpace(ver.Release)
	}
	native := keenetic.IsNativeAWG31Supported(ver.Release, ver.Title)
	mode := "userspace-3.1"
	if native {
		mode = "native-3.1"
	}
	return api.PlatformDeviceInfo{
		Platform:          "keenetic",
		Model:             model,
		OSRelease:         osLabel,
		NativeSupported:   native,
		SupportsSplitWiFi: true,
		AWGMode:           mode,
	}
}

func (k *keeneticPlatformAPI) AuditReport(ctx context.Context) any {
	rep, err := keenetic.RunAudit(ctx, k.client)
	if err != nil {
		return nil
	}
	return rep
}

func (k *keeneticPlatformAPI) ListLANSegments(ctx context.Context) []api.SetupSegment {
	ifaces, err := k.client.GetInterfaces(ctx)
	if err != nil {
		return nil
	}
	out := make([]api.SetupSegment, 0)
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Type != "Bridge" && !strings.HasPrefix(iface.ID, "Bridge") {
			continue
		}
		desc := strings.TrimSpace(iface.Description)
		if desc == "" {
			desc = iface.ID
		}
		out = append(out, api.SetupSegment{
			ID:          iface.ID,
			Bridge:      setup.NormalizeBridgeName(iface.ID),
			Description: desc,
			Address:     iface.Address,
		})
	}
	return out
}

func (k *keeneticPlatformAPI) ListSystemTunnels(ctx context.Context) []api.SystemTunnelInfo {
	ifaces, err := k.client.GetInterfaceSnapshot(ctx)
	if err != nil {
		ifaces, err = k.client.GetInterfaces(ctx)
	}
	if err != nil {
		return nil
	}
	type rcReader interface {
		GetInterfaceConfig(ctx context.Context, name string) (*rci.RunningInterfaceConfig, error)
	}
	reader, hasRC := k.client.(rcReader)

	out := make([]api.SystemTunnelInfo, 0)
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Type != keeneticvpn.TypeWireguard || keeneticvpn.IsAmnisOwned(iface) {
			continue
		}
		info := rciInterfaceToTunnelInfo(iface)
		if hasRC {
			if rc, rcErr := reader.GetInterfaceConfig(ctx, iface.ID); rcErr == nil && rc != nil {
				mergeRunningTunnelConfig(&info, rc)
			}
		}
		out = append(out, info)
	}
	return out
}

func rciInterfaceToTunnelInfo(iface *rci.InterfaceStatus) api.SystemTunnelInfo {
	info := api.SystemTunnelInfo{
		Name:        iface.ID,
		Description: strings.TrimSpace(iface.Description),
		Endpoint:    "SYSTEM",
		Iface:       fmt.Sprintf("nwg%d", iface.Index),
		Address:     strings.TrimSpace(iface.Address),
		MTU:         iface.MTU,
		Connected:   iface.Link.Value() && iface.Connected.Value(),
	}
	if iface.Wireguard == nil {
		return info
	}
	info.PublicKey = iface.Wireguard.PublicKey
	if len(iface.Wireguard.Peer) == 0 {
		return info
	}
	p := &iface.Wireguard.Peer[0]
	if p.RemoteAddress != "" {
		if p.RemotePort > 0 {
			info.Endpoint = fmt.Sprintf("%s:%d", p.RemoteAddress, p.RemotePort)
		} else {
			info.Endpoint = p.RemoteAddress
		}
	}
	if p.RXBytes > 0 {
		info.RxBytes = uint64(p.RXBytes)
	}
	if p.TXBytes > 0 {
		info.TxBytes = uint64(p.TXBytes)
	}
	if p.LastHandshake > 0 {
		if p.LastHandshake >= 1_000_000_000 {
			info.HandshakeAgeSec = max(0, int(time.Since(time.Unix(int64(p.LastHandshake), 0)).Seconds()))
		} else {
			info.HandshakeAgeSec = p.LastHandshake
		}
	}
	return info
}

func mergeRunningTunnelConfig(info *api.SystemTunnelInfo, rc *rci.RunningInterfaceConfig) {
	if info.Description == "" {
		info.Description = strings.TrimSpace(rc.Description)
	}
	if rc.IP != nil {
		if info.Address == "" {
			info.Address = rc.IP.PrimaryAddress()
		}
		if info.MTU <= 0 {
			if v, err := strconv.Atoi(strings.TrimSpace(string(rc.IP.MTU))); err == nil && v > 0 {
				info.MTU = v
			}
		}
	}
	if rc.Wireguard == nil {
		return
	}
	if len(rc.Wireguard.Peer) > 0 {
		p := &rc.Wireguard.Peer[0]
		if (info.Endpoint == "" || info.Endpoint == "SYSTEM") && p.Endpoint != nil && strings.TrimSpace(p.Endpoint.Address) != "" {
			info.Endpoint = strings.TrimSpace(p.Endpoint.Address)
		}
		if info.PublicKey == "" && strings.TrimSpace(p.Key) != "" {
			info.PublicKey = strings.TrimSpace(p.Key)
		}
		if p.KeepaliveInterval != nil && p.KeepaliveInterval.Interval > 0 {
			info.Keepalive = p.KeepaliveInterval.Interval
		}
	}
	if asc := rc.Wireguard.ASC; asc != nil {
		obfs := make(map[string]string)
		addInt := func(k string, v *int) {
			if v != nil {
				obfs[k] = strconv.Itoa(*v)
			}
		}
		addInt("Jc", asc.Jc)
		addInt("Jmin", asc.Jmin)
		addInt("Jmax", asc.Jmax)
		addInt("S1", asc.S1)
		addInt("S2", asc.S2)
		addInt("S3", asc.S3)
		addInt("S4", asc.S4)
		for k, v := range map[string]string{
			"H1": string(asc.H1), "H2": string(asc.H2),
			"H3": string(asc.H3), "H4": string(asc.H4),
		} {
			if s := strings.TrimSpace(v); s != "" {
				obfs[k] = s
			}
		}
		if len(obfs) > 0 {
			info.ObfsParams = obfs
		}
		info.HeaderProtection = strings.TrimSpace(asc.HeaderProtectionKey) != ""
		info.DisableCookies = asc.DisableCookies != nil && *asc.DisableCookies != 0
		for _, cps := range []string{string(asc.I1), string(asc.I2), string(asc.I3), string(asc.I4), string(asc.I5)} {
			if strings.TrimSpace(cps) != "" {
				info.CPSCount++
			}
		}
	}
}

func (k *keeneticPlatformAPI) ApplySystemRelay(ctx context.Context, profile string, prev, next *config.RelayConfig) (*config.RelayConfig, error) {
	updated, _, err := keeneticvpn.ApplySystemRelay(ctx, k.client, profile, prev, next)
	return updated, err
}

func (k *keeneticPlatformAPI) ProvisionSplitWiFi(ctx context.Context, spec api.SplitWiFiSpec) (string, error) {
	return k.client.ProvisionSplitWiFiSegment(ctx, rci.SplitWiFiConfig{
		SSID:       spec.SSID,
		Password:   spec.Password,
		SubnetCIDR: spec.SubnetCIDR,
	})
}

func (k *keeneticPlatformAPI) ApplyDNSPlatformSettings(ctx context.Context, disableIPv6, forceDoH bool, localUpstream string, dohURLs []string) {
	_ = k.client.SetIPv6State(ctx, !disableIPv6)
	if localUpstream == "" && forceDoH && len(dohURLs) > 0 {
		_ = k.client.ConfigureDoH(ctx, dohURLs)
	}
}
