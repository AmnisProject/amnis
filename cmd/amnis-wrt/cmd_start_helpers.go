package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
	"github.com/AmnisProject/amnis/internal/platform/webui"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func configureOpenWrtDNSBridge(bridge *dns.AmnisDNSBridge, cfg *config.AmnisConfig, listenPort int) {
	bridge.SetListenPort(listenPort)
	bridge.SetDisableIPv6(cfg.Network.DisableIPv6)
	bridge.SetAllowPlaintextFallback(cfg.DNS.AllowPlaintextFallback)
	if cfg.DNS.LocalUpstream != "" {
		bridge.SetUpstreamAddr(cfg.DNS.LocalUpstream)
	}
	// OpenWrt stock dnsmasq does not terminate DoH natively; use built-in Go RFC 8484 DoH
	// whenever BuiltInDoH is enabled or ForceDoH is requested without a custom local DoH upstream.
	useBuiltInDoH := cfg.DNS.BuiltInDoH || (cfg.DNS.ForceDoH && cfg.DNS.LocalUpstream == "")
	upstreams := cfg.DNS.Upstreams
	if useBuiltInDoH && len(upstreams) == 0 {
		upstreams = config.DefaultDoHUpstreams()
	}
	bridge.SetBuiltInDoH(useBuiltInDoH, upstreams)
	bridge.SetSplitZones(cfg.DNS.SplitZones)
}

func attachOpenWrtControlAPI(
	app *App,
	cfg *config.AmnisConfig,
	cfgMgr *config.Manager,
	hub *telemetry.Hub,
	ulmCoord *ulm.Coordinator,
	devTracker *devices.Tracker,
	dnsBridge *dns.AmnisDNSBridge,
	anchorBridge string,
	orchestrator *supervisor.Manager,
) {
	if cfg == nil || !cfg.WebUI.Enabled {
		return
	}
	hub.EnableHistory(120)
	srv := api.NewServer(&api.Deps{
		ConfigMgr:     cfgMgr,
		Hub:           hub,
		ULMCoord:      ulmCoord,
		DevTracker:    devTracker,
		DNSBridge:     dnsBridge,
		VPNStore:      app.vpnStoreInstance(),
		Platform:      openwrt.NewAPIController(app.netstack(), anchorBridge),
		NetMgr:        app.netstack(),
		SetupSvc:      app.newSetupService(cfgMgr),
		StaticHandler: webui.Handler(),
		ServiceAction: func(sCtx context.Context, action string) error {
			return runService(sCtx, []string{action}, app)
		},
		IsPaused: isServicePaused,
		PIDFile:  platform.DefaultPaths().PIDFile,
		Version:  version,
		Log:      app.log,
	})
	dnsBridge.SetEventSink(srv.Broker().PublishDNS)
	orchestrator.Register(srv)
}

func registerOpenWrtVPNPayloads(
	cfg *config.AmnisConfig,
	fetcher vpn.DataFetcher,
	netMgr netstack.Manager,
	orchestrator *supervisor.Manager,
	l *logger.Logger,
) string {
	store := vpn.NewStore(cfg.Payload.VPNProfilesDir, fetcher, l)
	userspaceIdx := 0
	primaryIface := ""

	for i := range cfg.Connections {
		conn := &cfg.Connections[i]
		if !conn.Enabled {
			continue
		}
		pol := config.ResolveRoutePolicy(conn.RouteID)
		data, err := store.Get(conn.Profile)
		if err != nil {
			l.Error("failed to load vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}
		tCfg, err := parsers.Parse(string(data), l.Logger)
		if err != nil {
			l.Error("failed to parse vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}
		effCfg, err := vpn.EffectiveTransportConfig(tCfg, conn.Relay)
		if err != nil {
			l.Error("invalid relay config for vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}

		uv := vpn.NewUserspaceProvisioner(conn.ID, netMgr, l)
		ifaceName := "awg0"
		if conn.Interface != "" && strings.HasPrefix(conn.Interface, "awg") {
			ifaceName = conn.Interface
		} else if userspaceIdx > 0 {
			ifaceName = fmt.Sprintf("awg%d", userspaceIdx)
		}
		uv.SetInterfaceName(ifaceName)
		userspaceIdx++
		uv.SetRouteID(pol.RouteID)
		uv.SetConfig(effCfg)

		orchestrator.Register(wrapWithFailover(conn, store, tCfg, uv, l))
		if primaryIface == "" {
			primaryIface = ifaceName
		}
		l.Info("registered OpenWrt userspace AWG 3.1+ vpn payload",
			slog.String(logger.KeyOp, logger.OpBootstrap),
			slog.String(logger.KeyPayload, conn.ID),
			slog.String(logger.KeyIface, ifaceName),
			slog.String(logger.KeyEndpoint, effCfg.Endpoint),
			slog.Int(logger.KeyTable, pol.TableID))
	}
	return primaryIface
}

func wrapWithFailover(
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
		if raw, err := store.Get(bp); err == nil {
			if parsed, pErr := parsers.Parse(string(raw), l.Logger); pErr == nil {
				backupCfg = parsed
			}
		}
	}
	slots := vpn.BuildFailoverSlots(conn, primaryCfg, backupCfg)
	if len(slots) <= 1 {
		return target
	}
	return vpn.NewFailoverController(target, *conn.Failover, slots, l)
}

func ensureRouteIPSets(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, ulmCoord *ulm.Coordinator, l *logger.Logger) {
	var cidrsByRoute map[ulm.RouteID][]string
	if ulmCoord != nil {
		cidrsByRoute = ulmCoord.CIDRsByRoute()
	}
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		exists, err := netMgr.IPSet().Exists(ctx, pol.IPSetName)
		if err != nil || !exists {
			if cErr := netMgr.IPSet().Create(ctx, pol.IPSetName, "hash:net"); cErr != nil {
				l.Warn("failed to ensure nftables interval set", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, cErr))
			}
			if cidrs := cidrsByRoute[ulm.RouteID(pol.RouteID)]; len(cidrs) > 0 {
				_ = netMgr.IPSet().AddBatch(ctx, pol.IPSetName, cidrs)
			}
		}
	}
}

func applyRouteMangleRules(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, l *logger.Logger) {
	for _, pol := range config.ActiveRoutePolicies(cfg) {
		if err := netMgr.Firewall().ApplyMangleRules(ctx, pol.Fwmark, pol.IPSetName); err != nil {
			l.Warn("failed to apply nftables mangle rules", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, err))
		}
	}
	applySiteToSiteSubnets(ctx, cfg, netMgr, l)
}

func applySiteToSiteSubnets(ctx context.Context, cfg *config.AmnisConfig, netMgr netstack.Manager, l *logger.Logger) {
	if cfg == nil || netMgr == nil {
		return
	}
	local := config.LocalInterfacePrefixes(setup.NormalizeBridgeName(cfg.Network.AnchorInterface))
	safe, skipped := config.FilterSafeSubnetRoutes(cfg.Network.SiteToSiteSubnets, local)
	for _, s := range skipped {
		l.Warn("skipping unsafe site-to-site subnet (overlaps local LAN or invalid)",
			slog.String(logger.KeyOp, "firewall-apply"),
			slog.String("cidr", s.CIDR))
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

func runPeriodicMaintenance(
	ctx context.Context,
	cfgMgr *config.Manager,
	netMgr netstack.Manager,
	dnsHook *openwrt.DNSInterceptor,
	ulmCoord *ulm.Coordinator,
	devTracker *devices.Tracker,
	anchorBridge string,
	listenPort int,
	l *logger.Logger,
) {
	ruleTicker := time.NewTicker(60 * time.Second)
	ulmTicker := time.NewTicker(6 * time.Hour)
	defer ruleTicker.Stop()
	defer ulmTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ruleTicker.C:
			curCfg := cfgMgr.Get()
			ensureRouteIPSets(ctx, curCfg, netMgr, ulmCoord, l)
			applyRouteMangleRules(ctx, curCfg, netMgr, l)
			_ = dnsHook.InstallHook(ctx, anchorBridge, listenPort)
			if devTracker != nil {
				_ = devTracker.SyncKernel(ctx, curCfg.Devices)
			}
		case <-ulmTicker.C:
			if err := ulmCoord.RefreshAll(ctx, func() ulm.Engine { return ulm.NewRadixEngine(l.Logger) }); err != nil {
				l.Warn("periodic ULM refresh warning", slog.Any(logger.KeyError, err))
			}
		}
	}
}
