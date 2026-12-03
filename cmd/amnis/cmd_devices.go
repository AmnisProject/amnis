package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/devices"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
)

type rciHotspotSource struct{ client rci.KeeneticClient }

func (s rciHotspotSource) ListHotspotHosts(ctx context.Context) ([]devices.HotspotHost, error) {
	if s.client == nil {
		return nil, nil
	}
	raw, err := s.client.GetHotspotDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]devices.HotspotHost, 0, len(raw))
	for i := range raw {
		h := &raw[i]
		out = append(out, devices.HotspotHost{
			MAC: h.MAC, IP: h.IP, Name: h.Name, Hostname: h.Hostname,
			Interface: h.Interface.ID, Active: h.Active.Value(),
			RxBytes: h.RxBytes, TxBytes: h.TxBytes,
		})
	}
	return out, nil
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

func newDeviceTracker(client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) *devices.Tracker {
	return devices.NewTracker(rciHotspotSource{client: client}, netstackDeviceApplier{netMgr: netMgr}, l)
}

func runDevices(ctx context.Context, args []string, cfg *config.AmnisConfig, mgr *config.Manager, client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis devices <list|set|reset> [options]",
			"  list [--json]                                   List discovered LAN clients & policies",
			"  set <mac> <split|full|direct> [--route N] [--name label]",
			"  reset <mac>                                     Reset device to default split policy",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		tracker := newDeviceTracker(client, netMgr, l)
		list, err := tracker.Refresh(ctx, cfg.Devices)
		if err != nil && len(list) == 0 {
			return fmt.Errorf("devices: failed to query hotspot: %w", err)
		}
		if hasFlag(args, "--json") {
			return writeJSON(os.Stdout, list)
		}
		renderDevicesTable(list)
		return nil
	}
	switch args[0] {
	case "set":
		return runDevicesSet(ctx, args[1:], mgr, client, netMgr, l)
	case "reset", "del", "rm":
		return runDevicesReset(ctx, args[1:], mgr, client, netMgr, l)
	default:
		return fmt.Errorf("unknown devices subcommand: %s (expected list|set|reset)", args[0])
	}
}

func filterDevicesWithoutMAC(list []config.DevicePolicy, normMAC string) []config.DevicePolicy {
	kept := make([]config.DevicePolicy, 0, len(list)+1)
	for _, d := range list {
		if existing, err := config.NormalizeMAC(d.MAC); err == nil && existing == normMAC {
			continue
		}
		kept = append(kept, d)
	}
	return kept
}

func runDevicesSet(ctx context.Context, args []string, mgr *config.Manager, client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) error {
	fs := flag.NewFlagSet("devices set", flag.ContinueOnError)
	var routeID uint
	var customName string
	fs.UintVar(&routeID, "route", 1, "Route profile ID (1..16) for full VPN mode")
	fs.StringVar(&customName, "name", "", "Optional friendly device label")

	var positional, flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if (args[i] == "--route" || args[i] == "-route" || args[i] == "--name" || args[i] == "-name") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		positional = append(positional, args[i])
	}
	if err := fs.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if len(positional) < 2 {
		return errors.New("usage: amnis devices set <mac> <split|full|direct> [--route 1] [--name label]")
	}
	normMAC, err := config.NormalizeMAC(positional[0])
	if err != nil {
		return err
	}
	mode, ok := devices.NormalizeMode(strings.ToLower(strings.TrimSpace(positional[1])))
	if !ok {
		return fmt.Errorf("devices: invalid mode %q (expected split|full|direct)", positional[1])
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		kept := filterDevicesWithoutMAC(c.Devices, normMAC)
		if mode != config.DeviceModeSplit {
			pol := config.DevicePolicy{MAC: normMAC, Name: strings.TrimSpace(customName), Mode: mode}
			if mode == config.DeviceModeFullVPN {
				pol.RouteID = uint32(routeID)
			}
			kept = append(kept, pol)
		}
		c.Devices = kept
		return nil
	}); err != nil {
		return err
	}
	if isProcessAlive(resolvePIDFile()) {
		if syncErr := newDeviceTracker(client, netMgr, l).SyncKernel(ctx, mgr.Get().Devices); syncErr != nil {
			renderLines("  " + tui.BadgeWarn("Saved policy, but kernel sync failed: "+syncErr.Error()))
		}
	}
	renderLines("  " + tui.BadgeOK(fmt.Sprintf("Device %s policy set to %s.", normMAC, mode)))
	return nil
}

func runDevicesReset(ctx context.Context, args []string, mgr *config.Manager, client rci.KeeneticClient, netMgr netstack.Manager, l *logger.Logger) error {
	if len(args) < 1 || isHelpFlag(args[0]) {
		return errors.New("usage: amnis devices reset <mac>")
	}
	normMAC, err := config.NormalizeMAC(args[0])
	if err != nil {
		return err
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		c.Devices = filterDevicesWithoutMAC(c.Devices, normMAC)
		return nil
	}); err != nil {
		return err
	}
	if isProcessAlive(resolvePIDFile()) {
		if syncErr := newDeviceTracker(client, netMgr, l).SyncKernel(ctx, mgr.Get().Devices); syncErr != nil {
			renderLines("  " + tui.BadgeWarn("Saved policy, but kernel sync failed: "+syncErr.Error()))
		}
	}
	renderLines("  " + tui.BadgeOK(fmt.Sprintf("Device %s reset to default split policy.", normMAC)))
	return nil
}

func renderDevicesTable(list []devices.DeviceInfo) {
	fmt.Printf("\n  %s %s %s %s %s %s\n",
		tui.Gray(tui.PadRight("MAC", 17)), tui.Gray(tui.PadRight("IP", 15)),
		tui.Gray(tui.PadRight("NAME", 18)), tui.Gray(tui.PadRight("STATE", 7)),
		tui.Gray(tui.PadRight("POLICY", 9)), tui.Gray("ROUTE"))
	fmt.Println("  " + tui.Gray(strings.Repeat("─", 74)))
	if len(list) == 0 {
		fmt.Println("  " + tui.Gray("No LAN devices discovered (ensure Keenetic RCI :79 is reachable)."))
	} else {
		for i := range list {
			d := &list[i]
			state := tui.Gray(tui.PadRight("off", 7))
			if d.Active {
				state = tui.Green(tui.PadRight("online", 7))
			}
			policy := tui.Gray(tui.PadRight(d.Mode, 9))
			if d.Mode == config.DeviceModeFullVPN {
				policy = tui.BoldCyan(tui.PadRight(d.Mode, 9))
			} else if d.Mode == config.DeviceModeDirect {
				policy = tui.Amber(tui.PadRight(d.Mode, 9))
			}
			route := "-"
			if d.Mode == config.DeviceModeFullVPN {
				route = fmt.Sprintf("#%d", d.RouteID)
			}
			fmt.Printf("  %s %s %s %s %s %s\n",
				tui.PadRight(d.MAC, 17), tui.PadRight(d.IP, 15),
				tui.Bold(tui.PadRight(d.Name, 18)), state, policy, route)
		}
	}
	fmt.Println()
}
