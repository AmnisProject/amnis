// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

// NetstackDeviceApplier adapts netstack.Manager to devices.KernelApplier.
type NetstackDeviceApplier struct{ NetMgr netstack.Manager }

// ApplyDeviceRules delegates per-device kernel rules to the platform's FirewallManager.
func (a NetstackDeviceApplier) ApplyDeviceRules(ctx context.Context, rules []devices.KernelRule) (string, error) {
	if a.NetMgr == nil {
		return "", nil
	}
	fwRules := make([]netstack.DeviceRule, 0, len(rules))
	for _, r := range rules {
		fwRules = append(fwRules, netstack.DeviceRule{
			MAC: r.MAC, IP: r.IP, Mode: r.Mode, RouteID: r.RouteID, Fwmark: r.Fwmark,
		})
	}
	return a.NetMgr.Firewall().ApplyDeviceRules(ctx, a.NetMgr.IPSet(), fwRules)
}

// NetstackDeviceAccountant adapts FirewallManager accounting as a fallback to nf_conntrack.
type NetstackDeviceAccountant struct {
	NetMgr   netstack.Manager
	VPNIface string
}

// SyncDeviceAccounting reconciles per-client accounting rules on the VPN interface.
func (a NetstackDeviceAccountant) SyncDeviceAccounting(ctx context.Context, clientIPs []string) error {
	if a.NetMgr == nil || a.VPNIface == "" {
		return nil
	}
	return a.NetMgr.Firewall().SyncDeviceAccounting(ctx, a.VPNIface, clientIPs)
}

// ReadDeviceAccounting reads cumulative VPN RX/TX bytes per client IP.
func (a NetstackDeviceAccountant) ReadDeviceAccounting(ctx context.Context) (map[string]devices.TrafficStats, error) {
	if a.NetMgr == nil {
		return map[string]devices.TrafficStats{}, nil
	}
	raw, err := a.NetMgr.Firewall().ReadDeviceAccounting(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]devices.TrafficStats, len(raw))
	for ip, st := range raw {
		out[ip] = devices.TrafficStats{VPNRxBytes: st.VPNRxBytes, VPNTxBytes: st.VPNTxBytes}
	}
	return out, nil
}

// AttachDeviceAccountant wires FastNAT-safe ConntrackAccountant with FirewallManager fallback.
func AttachDeviceAccountant(ctx context.Context, devTracker *devices.Tracker, netMgr netstack.Manager, vpnIface string) {
	ct := devices.NewConntrackAccountant("")
	if ct.Available() {
		devTracker.SetAccountant(ct)
		go ct.RunLoop(ctx, 5*time.Second)
		return
	}
	devTracker.SetAccountant(NetstackDeviceAccountant{NetMgr: netMgr, VPNIface: vpnIface})
}

// NewDNSTelemetryProvider wraps AmnisDNSBridge counters for telemetry.Hub.
func NewDNSTelemetryProvider(dnsBridge *dns.AmnisDNSBridge) *telemetry.DNSProvider {
	return telemetry.NewDNSProvider(dnsBridge.Stats).WithExtendedStats(func() telemetry.DNSSnapshot {
		ext := dnsBridge.ExtendedStats()
		ups := make([]telemetry.DNSUpstreamStat, len(ext.Upstreams))
		for i, u := range ext.Upstreams {
			ups[i] = telemetry.DNSUpstreamStat{
				Target: u.Target, Role: u.Role, Queries: u.Queries, AvgLatencyMs: u.AvgLatencyMs,
			}
		}
		return telemetry.DNSSnapshot{
			QueriesTotal: ext.Queries, HitsTotal: ext.Hits, BypassTotal: ext.Bypass,
			DirectDevTotal: ext.DirectDev, BlockedAAAA: ext.BlockedAAAA,
			AvgLatencyMs: ext.AvgLatencyMs, Upstreams: ups,
		}
	})
}

// NewULMCoordinator initializes an ULM coordinator populated with all configured providers.
func NewULMCoordinator(cfg *config.AmnisConfig, fetcher ulm.StreamFetcher, l *logger.Logger) *ulm.Coordinator {
	cache := ulm.NewCacheManager(cfg.ULM.CacheDir, l.Logger)
	coord := ulm.NewCoordinator(
		ulm.NewRadixEngine(l.Logger),
		ulm.NewL3Engine(),
		ulm.NewFetcher(fetcher, l.Logger),
		ulm.NewNormalizer(),
		cache,
		l.Logger,
	)
	for _, pc := range cfg.ULM.Providers {
		coord.RegisterProvider(&ulm.Provider{
			ID: pc.ID, Name: pc.Name, URL: pc.URL,
			RouteID: ulm.RouteID(pc.RouteID), Tags: pc.Tags,
		})
	}
	return coord
}

// SyncBuiltInLists ensures configured curated ULM 2.0 lists exist on disk.
func SyncBuiltInLists(ctx context.Context, cfg *config.AmnisConfig, l *logger.Logger) {
	if cfg == nil {
		return
	}
	catalog.MustLoad().SyncConfigured(ctx, cfg.ULM.Providers, l)
}

// ConfigureDNSBridge applies DNS, IPv6, Built-in DoH, and Split-DNS settings to AmnisDNSBridge.
// When autoDoHOnForce is true (OpenWrt, where stock dnsmasq lacks DoH), Built-in Go DoH activates
// automatically whenever ForceDoH is enabled without a custom LocalUpstream.
func ConfigureDNSBridge(bridge *dns.AmnisDNSBridge, cfg *config.AmnisConfig, listenPort int, autoDoHOnForce bool) {
	bridge.SetListenPort(listenPort)
	bridge.SetDisableIPv6(cfg.Network.DisableIPv6)
	bridge.SetAllowPlaintextFallback(cfg.DNS.AllowPlaintextFallback)
	if cfg.DNS.LocalUpstream != "" {
		bridge.SetUpstreamAddr(cfg.DNS.LocalUpstream)
	}
	useDoH := cfg.DNS.BuiltInDoH || (autoDoHOnForce && cfg.DNS.ForceDoH && cfg.DNS.LocalUpstream == "")
	upstreams := cfg.DNS.Upstreams
	if useDoH && len(upstreams) == 0 {
		upstreams = config.DefaultDoHUpstreams()
	}
	bridge.SetBuiltInDoH(useDoH, upstreams)
	bridge.SetSplitZones(cfg.DNS.SplitZones)
}

// WrapWithFailover attaches FailoverController when failover is enabled and >=2 slots exist.
func WrapWithFailover(
	conn *config.ActiveConnection,
	store *vpn.Store,
	primaryCfg *parsers.TransportConfig,
	target vpn.FailoverTarget,
	l *logger.Logger,
) supervisor.Payload {
	if conn == nil || conn.Failover == nil || !conn.Failover.Enabled {
		return target
	}
	var backupCfg *parsers.TransportConfig
	if bp := strings.TrimSpace(conn.Failover.BackupProfile); bp != "" && store != nil {
		raw, err := store.Get(bp)
		if err != nil {
			l.Warn("failover backup profile unavailable; continuing without backup slot",
				slog.String(logger.KeyPath, bp), slog.Any(logger.KeyError, err))
		} else if parsed, pErr := parsers.Parse(string(raw), l.Logger); pErr != nil {
			l.Warn("failed to parse failover backup profile",
				slog.String(logger.KeyPath, bp), slog.Any(logger.KeyError, pErr))
		} else {
			backupCfg = parsed
		}
	}
	slots := vpn.BuildFailoverSlots(conn, primaryCfg, backupCfg)
	if len(slots) <= 1 {
		l.Warn("failover enabled but fewer than 2 valid candidate slots resolved; running primary directly",
			slog.String(logger.KeyPayload, conn.ID))
		return target
	}
	ctrl := vpn.NewFailoverController(target, *conn.Failover, slots, l)
	l.Info("auto-failover controller attached to VPN payload",
		slog.String(logger.KeyOp, logger.OpBootstrap),
		slog.String(logger.KeyPayload, conn.ID),
		slog.String("mode", conn.Failover.EffectiveMode()),
		slog.Int(logger.KeyCount, len(slots)))
	return ctrl
}

// EnsureRouteIPSets creates missing per-route sets and injects cached L3 CIDRs.
func EnsureRouteIPSets(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, ulmCoord *ulm.Coordinator, l *logger.Logger) {
	var cidrsByRoute map[ulm.RouteID][]string
	if ulmCoord != nil {
		cidrsByRoute = ulmCoord.CIDRsByRoute()
	}
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		exists, err := netMgr.IPSet().Exists(ctx, pol.IPSetName)
		if err != nil || !exists {
			if cErr := netMgr.IPSet().Create(ctx, pol.IPSetName, "hash:net"); cErr != nil {
				l.Warn("failed to ensure route set", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, cErr))
			}
			if cidrs := cidrsByRoute[ulm.RouteID(pol.RouteID)]; len(cidrs) > 0 {
				_ = netMgr.IPSet().AddBatch(ctx, pol.IPSetName, cidrs)
			}
		}
	}
}

// ApplySiteToSiteSubnets filters unsafe LAN-overlapping CIDRs and applies AMNIS_S2S rules.
func ApplySiteToSiteSubnets(
	ctx context.Context,
	cfg *config.AmnisConfig,
	netMgr netstack.Manager,
	localFn func(bridge string) []netip.Prefix,
	l *logger.Logger,
) {
	if cfg == nil || netMgr == nil {
		return
	}
	if localFn == nil {
		localFn = func(br string) []netip.Prefix {
			return config.LocalInterfacePrefixes(setup.NormalizeBridgeName(br))
		}
	}
	safe, skipped := config.FilterSafeSubnetRoutes(cfg.Network.SiteToSiteSubnets, localFn(cfg.Network.AnchorInterface))
	for _, s := range skipped {
		l.Warn("skipping unsafe site-to-site subnet (overlaps local LAN or invalid)",
			slog.String(logger.KeyOp, "firewall-apply"), slog.String("cidr", s.CIDR))
	}
	rules := make([]netstack.SubnetRule, 0, len(safe))
	for _, r := range safe {
		pol := config.ResolveRoutePolicy(r.RouteID)
		rules = append(rules, netstack.SubnetRule{CIDR: r.CIDR, RouteID: pol.RouteID, Fwmark: pol.Fwmark})
	}
	if err := netMgr.Firewall().ApplySubnetRules(ctx, rules); err != nil {
		l.Warn("failed to apply site-to-site subnet rules", slog.Any(logger.KeyError, err))
	}
}

// ApplyRouteMangleRules applies per-route fwmark mangle rules and site-to-site subnets.
func ApplyRouteMangleRules(
	ctx context.Context,
	cfg *config.AmnisConfig,
	netMgr netstack.Manager,
	localFn func(bridge string) []netip.Prefix,
	l *logger.Logger,
) {
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		if err := netMgr.Firewall().ApplyMangleRules(ctx, pol.Fwmark, pol.IPSetName); err != nil {
			l.Warn("failed to apply mangle rules", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, err))
		}
	}
	ApplySiteToSiteSubnets(ctx, cfg, netMgr, localFn, l)
}
