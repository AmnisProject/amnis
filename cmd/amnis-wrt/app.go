package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/core/dns"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/telemetry"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/network"
	"github.com/AmnisProject/amnis/internal/platform/openwrt"
)

// App lazily wires OpenWrt platform adapters with zero Keenetic/RCI dependencies.
type App struct {
	log *logger.Logger

	cfgOnce   sync.Once
	cfgMgr    *config.Manager
	cfg       *config.AmnisConfig
	netOnce   sync.Once
	netMgr    netstack.Manager
	guardOnce sync.Once
	guard     *network.AstGuard
	vpnOnce   sync.Once
	vpnStore  *vpn.Store
	procdOnce sync.Once
	procd     *openwrt.ProcdService
	dnsOnce   sync.Once
	dnsHook   *openwrt.DNSInterceptor
	hostOnce  sync.Once
	hosts     *openwrt.HostDiscovery
}

func newApp(l *logger.Logger) *App {
	return &App{log: l}
}

func (a *App) config() (*config.AmnisConfig, *config.Manager) {
	a.cfgOnce.Do(func() {
		a.cfgMgr = config.NewManager(a.log)
		cfg, err := a.cfgMgr.Load("")
		if err != nil {
			a.log.Warn("failed to load config, using OpenWrt defaults", slog.Any(logger.KeyError, err))
			cfg = config.Default()
		}
		a.cfg = cfg
	})
	if cur := a.cfgMgr.Get(); cur != nil {
		return cur, a.cfgMgr
	}
	return a.cfg, a.cfgMgr
}

func (a *App) netstack() netstack.Manager {
	a.netOnce.Do(func() {
		a.netMgr = openwrt.NewNetstackManager(a.log)
	})
	return a.netMgr
}

func (a *App) astGuard() *network.AstGuard {
	a.guardOnce.Do(func() {
		a.guard = network.NewAstGuard(a.log, network.NewDefaultPolicy())
	})
	return a.guard
}

func (a *App) vpnStoreInstance() *vpn.Store {
	a.vpnOnce.Do(func() {
		cfg, _ := a.config()
		a.vpnStore = vpn.NewStore(cfg.Payload.VPNProfilesDir, a.astGuard(), a.log)
	})
	return a.vpnStore
}

func (a *App) procdService() *openwrt.ProcdService {
	a.procdOnce.Do(func() {
		a.procd = openwrt.NewProcdService(a.log)
	})
	return a.procd
}

func (a *App) dnsInterceptor() *openwrt.DNSInterceptor {
	a.dnsOnce.Do(func() {
		a.dnsHook = openwrt.NewDNSInterceptor(a.log)
	})
	return a.dnsHook
}

func (a *App) hostDiscovery() *openwrt.HostDiscovery {
	a.hostOnce.Do(func() {
		a.hosts = openwrt.NewHostDiscovery()
	})
	return a.hosts
}

func (a *App) newDeviceTracker() *devices.Tracker {
	return devices.NewTracker(a.hostDiscovery(), netstackDeviceApplier{netMgr: a.netstack()}, a.log)
}

func (a *App) newSetupService(mgr *config.Manager) *setup.Service {
	procd := a.procdService()
	dnsHook := a.dnsInterceptor()
	return setup.NewService(setup.Deps{
		ConfigMgr: mgr,
		Log:       a.log,
		EnvPath:   platform.DefaultPaths().EnvFile,
		InstallHook: func(hCtx context.Context, spec setup.HookSpec) error {
			if strings.EqualFold(spec.Mode, "paused") {
				return dnsHook.RemoveHook(hCtx)
			}
			return dnsHook.InstallHook(hCtx, spec.Bridge, spec.Port)
		},
		DeployInit: procd.Install,
		StartService: func(sCtx context.Context) error {
			if procd.IsInstalled() {
				_ = procd.Enable(sCtx)
				return procd.Restart(sCtx)
			}
			return nil
		},
	})
}

type netstackDeviceApplier struct{ netMgr netstack.Manager }

func (a netstackDeviceApplier) ApplyDeviceRules(ctx context.Context, rules []devices.KernelRule) (string, error) {
	if a.netMgr == nil {
		return "", nil
	}
	fwRules := make([]netstack.DeviceRule, 0, len(rules))
	for _, r := range rules {
		fwRules = append(fwRules, netstack.DeviceRule{
			MAC: r.MAC, IP: r.IP, Mode: r.Mode, RouteID: r.RouteID, Fwmark: r.Fwmark,
		})
	}
	return a.netMgr.Firewall().ApplyDeviceRules(ctx, a.netMgr.IPSet(), fwRules)
}

type netstackDeviceAccountant struct {
	netMgr   netstack.Manager
	vpnIface string
}

func (a netstackDeviceAccountant) SyncDeviceAccounting(ctx context.Context, clientIPs []string) error {
	if a.netMgr == nil || a.vpnIface == "" {
		return nil
	}
	return a.netMgr.Firewall().SyncDeviceAccounting(ctx, a.vpnIface, clientIPs)
}

func (a netstackDeviceAccountant) ReadDeviceAccounting(ctx context.Context) (map[string]devices.TrafficStats, error) {
	if a.netMgr == nil {
		return map[string]devices.TrafficStats{}, nil
	}
	raw, err := a.netMgr.Firewall().ReadDeviceAccounting(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]devices.TrafficStats, len(raw))
	for ip, st := range raw {
		out[ip] = devices.TrafficStats{VPNRxBytes: st.VPNRxBytes, VPNTxBytes: st.VPNTxBytes}
	}
	return out, nil
}

func attachDeviceAccountant(ctx context.Context, devTracker *devices.Tracker, netMgr netstack.Manager, vpnIface string) {
	ct := devices.NewConntrackAccountant("")
	if ct.Available() {
		devTracker.SetAccountant(ct)
		go ct.RunLoop(ctx, 5*time.Second)
		return
	}
	devTracker.SetAccountant(netstackDeviceAccountant{netMgr: netMgr, vpnIface: vpnIface})
}

func newULMCoordinator(cfg *config.AmnisConfig, fetcher ulm.StreamFetcher, l *logger.Logger) *ulm.Coordinator {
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
			ID:      pc.ID,
			Name:    pc.Name,
			URL:     pc.URL,
			RouteID: ulm.RouteID(pc.RouteID),
			Tags:    pc.Tags,
		})
	}
	return coord
}

func newDNSTelemetryProvider(dnsBridge *dns.AmnisDNSBridge) *telemetry.DNSProvider {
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
