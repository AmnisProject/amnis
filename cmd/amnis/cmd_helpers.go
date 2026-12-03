package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/core/ulm/catalog"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/deploy"
	"github.com/AmnisProject/amnis/internal/platform/keenetic"
	"github.com/AmnisProject/amnis/internal/platform/keenetic/keeneticvpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/sysctx"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func registerVPNPayloads(
	ctx context.Context,
	cfg *config.AmnisConfig,
	vpnGuard vpn.DataFetcher,
	l *logger.Logger,
	client rci.KeeneticClient,
	netMgr netstack.Manager,
	orchestrator *supervisor.Manager,
) string {
	store := vpn.NewStore(cfg.Payload.VPNProfilesDir, vpnGuard, l)
	userspaceIdx := 0
	primaryIface := ""
	for _, conn := range cfg.Connections {
		if !conn.Enabled {
			continue
		}
		pol := config.ResolveRoutePolicy(conn.RouteID)
		data, err := store.Get(conn.Profile)
		if err != nil {
			if linuxIface := resolveSystemTunnelInterface(ctx, client, conn.Profile); linuxIface != "" {
				rciID := ""
				if !strings.HasPrefix(conn.Profile, "nwg") && !strings.HasPrefix(conn.Profile, "awg") {
					rciID = conn.Profile
				}
				sp := keeneticvpn.NewSystemProvisioner(conn.ID, rciID, linuxIface, client, netMgr, l)
				sp.SetRouteID(pol.RouteID)
				orchestrator.Register(sp)
				if primaryIface == "" {
					primaryIface = linuxIface
				}
				if conn.Relay != nil && conn.Relay.Enabled {
					l.Warn("relay override ignored for system-managed VPN interface; configure relay endpoint in Keenetic Web UI",
						slog.String(logger.KeyOp, logger.OpBootstrap),
						slog.String(logger.KeyIface, linuxIface),
						slog.String(logger.KeyEndpoint, conn.Relay.Endpoint()))
				}
				l.Info("registered system VPN payload",
					slog.String(logger.KeyOp, logger.OpBootstrap),
					slog.String(logger.KeyPayload, conn.ID),
					slog.String(logger.KeyIface, linuxIface),
					slog.Int(logger.KeyTable, pol.TableID))
				continue
			}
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
			l.Error("invalid relay configuration for vpn profile", slog.String(logger.KeyPath, conn.Profile), slog.Any(logger.KeyError, err))
			continue
		}

		useUserspace, reason := selectVPNBackendFor(conn.Backend)
		if useUserspace {
			uv := vpn.NewUserspaceProvisioner(conn.ID, netMgr, l)
			ifaceName := "awg0"
			if conn.Interface != "" && strings.HasPrefix(conn.Interface, "awg") {
				ifaceName = conn.Interface
				uv.SetInterfaceName(ifaceName)
			} else if userspaceIdx > 0 {
				ifaceName = fmt.Sprintf("awg%d", userspaceIdx)
				uv.SetInterfaceName(ifaceName)
			}
			userspaceIdx++
			uv.SetRouteID(pol.RouteID)
			uv.SetConfig(effCfg)
			orchestrator.Register(wrapWithFailover(&conn, store, tCfg, uv, l))
			if primaryIface == "" {
				primaryIface = ifaceName
			}
			l.Info("registered userspace AWG 3.1+ vpn payload",
				slog.String(logger.KeyOp, logger.OpBootstrap),
				slog.String(logger.KeyPayload, conn.ID),
				slog.String(logger.KeyEndpoint, effCfg.Endpoint),
				slog.Int(logger.KeyTable, pol.TableID),
				slog.String(logger.KeyReason, reason))
			continue
		}

		nv := keeneticvpn.NewNativeProvisioner(conn.ID, client, netMgr, l)
		if sc := sysctx.Get(); sc != nil && sc.Registry != nil {
			reg := sc.Registry
			nv.SetRefreshHook(func(rCtx context.Context) { _ = reg.Refresh(rCtx) })
		}
		nv.SetRouteID(pol.RouteID)
		nv.SetConfig(effCfg)
		orchestrator.Register(wrapWithFailover(&conn, store, tCfg, nv, l))
		if primaryIface == "" && conn.Interface != "" {
			primaryIface = conn.Interface
		}
		l.Info("registered native AWG 3.1+ vpn payload",
			slog.String(logger.KeyOp, logger.OpBootstrap),
			slog.String(logger.KeyPayload, conn.ID),
			slog.String(logger.KeyEndpoint, effCfg.Endpoint),
			slog.Int(logger.KeyTable, pol.TableID),
			slog.String(logger.KeyReason, reason))
	}
	return primaryIface
}

func resolveSystemTunnelInterface(ctx context.Context, client rci.KeeneticClient, profile string) string {
	if strings.HasPrefix(profile, "nwg") || strings.HasPrefix(profile, "awg") {
		return profile
	}
	if client != nil {
		if ifaces, err := client.GetInterfaces(ctx); err == nil {
			for i := range ifaces {
				if strings.EqualFold(ifaces[i].ID, profile) {
					if strings.EqualFold(ifaces[i].Type, keeneticvpn.TypeWireguard) {
						return fmt.Sprintf("nwg%d", ifaces[i].Index)
					}
					return ifaces[i].ID
				}
			}
		}
	}
	if strings.HasPrefix(profile, "Wireguard") {
		return "nwg" + strings.TrimPrefix(profile, "Wireguard")
	}
	return ""
}

func selectVPNBackendFor(preferred string) (userspace bool, reason string) {
	switch strings.ToLower(strings.TrimSpace(preferred)) {
	case "userspace":
		return true, "config-userspace"
	case "native":
		sc := sysctx.Get()
		if sc == nil || sc.OSVersion == "" || keenetic.IsNativeAWG31Supported(sc.OSVersion, "") {
			return false, "config-native"
		}
		return true, "config-native-fallback-legacy-os"
	}
	return selectVPNBackend()
}

// selectVPNBackend chooses native KeeneticOS 5.2+ RCI vs userspace amneziawg-go 3.1+.
// On KeeneticOS < 5.2, userspace is always selected so PreStart fails explicitly if amneziawg-go is missing.
func selectVPNBackend() (userspace bool, reason string) {
	switch os.Getenv("AMNIS_VPN_USERSPACE") {
	case "1", "true":
		return true, "env-override"
	case "0", "false":
		return false, "env-override"
	}
	sc := sysctx.Get()
	if sc != nil && keenetic.IsNativeAWG31Supported(sc.OSVersion, "") {
		return false, "keeneticos-5.2-native"
	}
	if hasUserspaceBinary() {
		return true, "keeneticos-legacy-userspace"
	}
	if sc != nil && sc.OSVersion != "" {
		return true, "keeneticos-legacy-requires-amneziawg-go"
	}
	return false, "default-native"
}

func hasUserspaceBinary() bool {
	if _, err := os.Stat(platform.DefaultPaths().AWGBin); err == nil {
		return true
	}
	_, err := exec.LookPath("amneziawg-go")
	return err == nil
}

// ensureBuiltInAIList keeps all configured built-in curated catalog lists synchronized on disk.
func ensureBuiltInAIList(ctx context.Context, cfg *config.AmnisConfig, l *logger.Logger) {
	if cfg == nil {
		return
	}
	catalog.MustLoad().SyncConfigured(ctx, cfg.ULM.Providers, l)
}

// ensureInitScriptSynced keeps an already-installed /opt/etc/init.d/S96amnis script
// in sync with the running binary after OTA or install.sh upgrades.
func ensureInitScriptSynced(ctx context.Context, l *logger.Logger) {
	if err := deploy.SyncInitScriptIfExists(ctx); err != nil {
		l.Warn("failed to sync init script", slog.Any(logger.KeyError, err))
	}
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
				l.Warn("failed to ensure hash:net ipset", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, cErr))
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
			l.Warn("failed to apply mangle rules", slog.String(logger.KeySet, pol.IPSetName), slog.Any(logger.KeyError, err))
		}
	}
	applySiteToSiteSubnets(ctx, cfg, netMgr, l)
}
