// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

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
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunDevices manages per-device MAC policies (split|full|direct) across Keenetic and OpenWrt.
func RunDevices(
	ctx context.Context,
	args []string,
	cfg *config.AmnisConfig,
	mgr *config.Manager,
	source devices.HotspotSource,
	netMgr netstack.Manager,
	pidFile string,
	l *logger.Logger,
) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis devices <list|set|reset> [options]",
			"  list [--json]                                   List discovered LAN clients & policies",
			"  set <mac> <split|full|direct> [--route N] [--name label]",
			"  reset <mac>                                     Reset device to default split policy",
		)
		return nil
	}
	if pidFile == "" {
		pidFile = ResolvePIDFile()
	}
	if len(args) == 0 || args[0] == "list" || args[0] == "--json" {
		tracker := devices.NewTracker(source, NetstackDeviceApplier{NetMgr: netMgr}, l)
		list, err := tracker.Refresh(ctx, cfg.Devices)
		if err != nil && len(list) == 0 {
			return fmt.Errorf("devices: failed to query LAN hosts: %w", err)
		}
		if HasFlag(args, "--json") {
			return WriteJSON(os.Stdout, list)
		}
		renderDevicesTable(list)
		return nil
	}
	switch args[0] {
	case "set":
		return runDevicesSet(ctx, args[1:], mgr, source, netMgr, pidFile, l)
	case "reset", "del", "rm":
		return runDevicesReset(ctx, args[1:], mgr, source, netMgr, pidFile, l)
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

func runDevicesSet(
	ctx context.Context,
	args []string,
	mgr *config.Manager,
	source devices.HotspotSource,
	netMgr netstack.Manager,
	pidFile string,
	l *logger.Logger,
) error {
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
	if routeID < 1 || routeID > uint(config.MaxRouteID) {
		return fmt.Errorf("devices: route must be 1..%d", config.MaxRouteID)
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		kept := filterDevicesWithoutMAC(c.Devices, normMAC)
		if mode != config.DeviceModeSplit {
			pol := config.DevicePolicy{MAC: normMAC, Name: strings.TrimSpace(customName), Mode: mode}
			if mode == config.DeviceModeFullVPN {
				pol.RouteID = uint32(routeID) //nolint:gosec // G115: routeID validated in 1..MaxRouteID above
			}
			kept = append(kept, pol)
		}
		c.Devices = kept
		return nil
	}); err != nil {
		return err
	}
	if IsProcessAlive(pidFile) {
		tracker := devices.NewTracker(source, NetstackDeviceApplier{NetMgr: netMgr}, l)
		if syncErr := tracker.SyncKernel(ctx, mgr.Get().Devices); syncErr != nil {
			RenderLines("  " + termui.BadgeWarn("Saved policy, but kernel sync failed: "+syncErr.Error()))
		}
	}
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Device %s policy set to %s.", normMAC, mode)))
	return nil
}

func runDevicesReset(
	ctx context.Context,
	args []string,
	mgr *config.Manager,
	source devices.HotspotSource,
	netMgr netstack.Manager,
	pidFile string,
	l *logger.Logger,
) error {
	if len(args) < 1 || IsHelpFlag(args[0]) {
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
	if IsProcessAlive(pidFile) {
		tracker := devices.NewTracker(source, NetstackDeviceApplier{NetMgr: netMgr}, l)
		if syncErr := tracker.SyncKernel(ctx, mgr.Get().Devices); syncErr != nil {
			RenderLines("  " + termui.BadgeWarn("Saved policy, but kernel sync failed: "+syncErr.Error()))
		}
	}
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Device %s reset to default split policy.", normMAC)))
	return nil
}

func renderDevicesTable(list []devices.DeviceInfo) {
	termui.Writef(os.Stdout, "\n  %s %s %s %s %s %s\n",
		termui.Gray(termui.PadRight("MAC", 17)), termui.Gray(termui.PadRight("IP", 15)),
		termui.Gray(termui.PadRight("NAME", 18)), termui.Gray(termui.PadRight("STATE", 7)),
		termui.Gray(termui.PadRight("POLICY", 9)), termui.Gray("ROUTE"))
	termui.Writeln(os.Stdout, "  "+termui.Gray(strings.Repeat("─", 74)))
	if len(list) == 0 {
		termui.Writeln(os.Stdout, "  "+termui.Gray("No LAN devices discovered yet."))
	} else {
		for i := range list {
			d := &list[i]
			state := termui.Gray(termui.PadRight("off", 7))
			if d.Active {
				state = termui.Green(termui.PadRight("online", 7))
			}
			policy := termui.Gray(termui.PadRight(d.Mode, 9))
			if d.Mode == config.DeviceModeFullVPN {
				policy = termui.BoldCyan(termui.PadRight(d.Mode, 9))
			} else if d.Mode == config.DeviceModeDirect {
				policy = termui.Amber(termui.PadRight(d.Mode, 9))
			}
			route := "-"
			if d.Mode == config.DeviceModeFullVPN {
				route = fmt.Sprintf("#%d", d.RouteID)
			}
			termui.Writef(os.Stdout, "  %s %s %s %s %s %s\n",
				termui.PadRight(d.MAC, 17), termui.PadRight(d.IP, 15),
				termui.Bold(termui.PadRight(d.Name, 18)), state, policy, route)
		}
	}
	termui.Writeln(os.Stdout)
}
