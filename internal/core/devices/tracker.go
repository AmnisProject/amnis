// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type cacheState struct {
	byIP    map[string]DeviceInfo
	byMAC   map[string]DeviceInfo
	list    []DeviceInfo
	backend string
}

// Tracker maintains a lock-free IP->Device snapshot merged from router hotspot data and amnis.json.
type Tracker struct {
	state   atomic.Pointer[cacheState]
	acct    atomic.Pointer[TrafficAccountant]
	source  HotspotSource
	applier KernelApplier
	log     *logger.Logger
}

// NewTracker constructs a per-device policy tracker.
func NewTracker(src HotspotSource, applier KernelApplier, l *logger.Logger) *Tracker {
	if l == nil {
		l = logger.NewDiscard()
	}
	t := &Tracker{
		source:  src,
		applier: applier,
		log:     l.WithComponent("devices"),
	}
	t.state.Store(&cacheState{
		byIP:  make(map[string]DeviceInfo),
		byMAC: make(map[string]DeviceInfo),
	})
	return t
}

// Refresh fetches hotspot devices, merges configured policies, and atomically publishes the cache.
func (t *Tracker) Refresh(ctx context.Context, policies []config.DevicePolicy) ([]DeviceInfo, error) {
	var hosts []HotspotHost
	var fetchErr error
	if t.source != nil {
		hosts, fetchErr = t.source.ListHotspotHosts(ctx)
		if fetchErr != nil {
			t.log.Warn("failed to refresh hotspot hosts; keeping configured policies",
				slog.String(logger.KeyOp, logger.OpReconcile),
				slog.Any(logger.KeyError, fetchErr))
		}
	}

	policyByMAC := make(map[string]config.DevicePolicy, len(policies))
	for _, p := range policies {
		norm, err := config.NormalizeMAC(p.MAC)
		if err != nil {
			continue
		}
		p.MAC = norm
		policyByMAC[norm] = p
	}

	merged := make(map[string]DeviceInfo, len(hosts)+len(policyByMAC))
	for _, h := range hosts {
		norm, err := config.NormalizeMAC(h.MAC)
		if err != nil {
			continue
		}
		info := DeviceInfo{
			MAC:       norm,
			IP:        strings.TrimSpace(h.IP),
			Name:      bestName(h.Name, h.Hostname, h.IP, norm),
			Hostname:  strings.TrimSpace(h.Hostname),
			Interface: strings.TrimSpace(h.Interface),
			Active:    h.Active,
			RxBytes:   h.RxBytes,
			TxBytes:   h.TxBytes,
			Mode:      config.DeviceModeSplit,
			RouteID:   1,
		}
		if p, ok := policyByMAC[norm]; ok {
			info.Mode = p.Mode
			if p.RouteID > 0 {
				info.RouteID = p.RouteID
			}
			if strings.TrimSpace(p.Name) != "" {
				info.Name = strings.TrimSpace(p.Name)
			}
		}
		merged[norm] = info
	}

	// Preserve configured policies for currently offline/unseen devices.
	for norm, p := range policyByMAC {
		if _, exists := merged[norm]; exists {
			continue
		}
		routeID := p.RouteID
		if routeID == 0 {
			routeID = 1
		}
		merged[norm] = DeviceInfo{
			MAC:     norm,
			Name:    bestName(p.Name, "", "", norm),
			Active:  false,
			Mode:    p.Mode,
			RouteID: routeID,
		}
	}

	acctStats := t.readAccounting(ctx)
	list := make([]DeviceInfo, 0, len(merged))
	byIP := make(map[string]DeviceInfo, len(merged))
	for k := range merged {
		info := merged[k]
		if st, ok := acctStats[info.MAC]; ok {
			info.VPNRxBytes += st.VPNRxBytes
			info.VPNTxBytes += st.VPNTxBytes
		}
		if info.IP != "" {
			if st, ok := acctStats[info.IP]; ok {
				info.VPNRxBytes += st.VPNRxBytes
				info.VPNTxBytes += st.VPNTxBytes
			}
		}
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Active != list[j].Active {
			return list[i].Active
		}
		if list[i].Mode != list[j].Mode {
			return list[i].Mode != config.DeviceModeSplit
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	for i := range list {
		if list[i].IP == "" {
			continue
		}
		// Active hosts take deterministic precedence over offline leases sharing the same IP.
		if _, exists := byIP[list[i].IP]; !exists {
			byIP[list[i].IP] = list[i]
		}
	}

	prevBackend := ""
	if cur := t.state.Load(); cur != nil {
		prevBackend = cur.backend
	}
	t.state.Store(&cacheState{
		byIP:    byIP,
		byMAC:   merged,
		list:    list,
		backend: prevBackend,
	})
	return list, fetchErr
}

// SyncKernel refreshes the hotspot cache and applies non-split device rules to the kernel firewall.
func (t *Tracker) SyncKernel(ctx context.Context, policies []config.DevicePolicy) error {
	list, fetchErr := t.Refresh(ctx, policies)
	if fetchErr != nil {
		return fetchErr
	}
	t.syncAccounting(ctx, list)
	if t.applier == nil {
		return nil
	}
	rules := t.BuildKernelRules(policies)
	backend, err := t.applier.ApplyDeviceRules(ctx, rules)
	if err != nil {
		return err
	}
	if cur := t.state.Load(); cur != nil {
		next := *cur
		next.backend = backend
		t.state.Store(&next)
	}
	return nil
}

// BuildKernelRules compiles configured policies into ordered kernel rules with resolved LAN IPs.
func (t *Tracker) BuildKernelRules(policies []config.DevicePolicy) []KernelRule {
	cur := t.state.Load()
	rules := make([]KernelRule, 0, len(policies))
	for _, p := range policies {
		if p.Mode != config.DeviceModeDirect && p.Mode != config.DeviceModeFullVPN {
			continue
		}
		norm, err := config.NormalizeMAC(p.MAC)
		if err != nil {
			continue
		}
		pol := config.ResolveRoutePolicy(p.RouteID)
		ip := ""
		if cur != nil {
			if info, ok := cur.byMAC[norm]; ok {
				ip = info.IP
			}
		}
		rules = append(rules, KernelRule{
			MAC:     norm,
			IP:      ip,
			Mode:    p.Mode,
			RouteID: pol.RouteID,
			Fwmark:  pol.Fwmark,
		})
	}
	return rules
}

// ResolveClientIP performs a lock-free lookup of a DNS client's routing mode and display name.
func (t *Tracker) ResolveClientIP(ip string) (mode, name string, routeID uint32, ok bool) {
	cur := t.state.Load()
	if cur == nil {
		return "", "", 0, false
	}
	info, found := cur.byIP[ip]
	if !found {
		return "", "", 0, false
	}
	return info.Mode, info.Name, info.RouteID, true
}

// Snapshot returns the last cached device list and active kernel match backend.
func (t *Tracker) Snapshot() PolicySnapshot {
	cur := t.state.Load()
	if cur == nil {
		return PolicySnapshot{}
	}
	copied := make([]DeviceInfo, len(cur.list))
	copy(copied, cur.list)
	return PolicySnapshot{Backend: cur.backend, Devices: copied}
}
