// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunVPNFailover manages auto-failover policies on the primary VPN connection.
func RunVPNFailover(args []string, cfg *config.AmnisConfig, mgr *config.Manager, onReload func()) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis vpn failover <status|set|on|off|clear> [options]",
			"  status [--json]                     Show configured VPN failover policy",
			"  set --mode <relay_fallback|backup_profile|both> [--backup name] [--threshold N] [--cooldown S] [--auto-failback]",
			"  on | off | clear                    Enable, disable, or clear failover on primary connection",
		)
		return nil
	}
	wantJSON := HasFlag(args, "--json")
	if len(args) == 0 || args[0] == "status" || (len(args) == 1 && wantJSON) {
		var fo *config.FailoverConfig
		if cfg != nil && len(cfg.Connections) > 0 {
			fo = cfg.Connections[0].Failover
		}
		if wantJSON {
			if fo == nil {
				fo = &config.FailoverConfig{}
			}
			return WriteJSON(os.Stdout, fo)
		}
		return renderVPNFailoverStatus(fo)
	}

	switch args[0] {
	case "set":
		return runVPNFailoverSet(args[1:], mgr, onReload)
	case "on", "enable":
		return runVPNFailoverToggle(true, mgr, onReload)
	case "off", "disable":
		return runVPNFailoverToggle(false, mgr, onReload)
	case "clear":
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			if len(c.Connections) == 0 {
				return errors.New("no active VPN connection configured")
			}
			c.Connections[0].Failover = nil
			return nil
		}); err != nil {
			return err
		}
		callReload(onReload)
		RenderLines("  " + termui.BadgeOK("Cleared VPN auto-failover configuration"))
		return nil
	default:
		return fmt.Errorf("unknown failover command: %s (expected status|set|on|off|clear)", args[0])
	}
}

func runVPNFailoverSet(args []string, mgr *config.Manager, onReload func()) error {
	fs := flag.NewFlagSet("vpn failover set", flag.ContinueOnError)
	var mode, backup string
	var threshold, cooldown, failbackInterval int
	var autoFailback bool
	fs.StringVar(&mode, "mode", config.FailoverModeRelayFallback, "Failover mode: relay_fallback|backup_profile|both")
	fs.StringVar(&backup, "backup", "", "Backup AWG 3.1+ profile filename in VPN store")
	fs.IntVar(&threshold, "threshold", config.DefaultFailoverThreshold, "Consecutive probe failures before switching")
	fs.IntVar(&cooldown, "cooldown", config.DefaultFailoverCooldownSec, "Anti-flap cooldown seconds between switches")
	fs.BoolVar(&autoFailback, "auto-failback", false, "Automatically attempt failback to primary slot")
	fs.IntVar(&failbackInterval, "failback-interval", config.DefaultFailbackIntervalSec, "Seconds between auto-failback checks")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	next := &config.FailoverConfig{
		Enabled:             true,
		Mode:                strings.ToLower(strings.TrimSpace(mode)),
		BackupProfile:       strings.TrimSpace(backup),
		FailThreshold:       threshold,
		CooldownSec:         cooldown,
		AutoFailback:        autoFailback,
		FailbackIntervalSec: failbackInterval,
	}
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		if len(c.Connections) == 0 {
			return errors.New("no active VPN connection configured")
		}
		if next.BackupProfile != "" {
			primary := c.Connections[0].Profile
			if strings.EqualFold(next.BackupProfile, primary) || strings.EqualFold(next.BackupProfile+".conf", primary) {
				next.BackupProfile = primary
			} else if c.Payload.VPNProfilesDir != "" {
				store := vpn.NewStore(c.Payload.VPNProfilesDir, nil, logger.NewDiscard())
				resolved, err := ResolveStoredProfile(store, next.BackupProfile)
				if err != nil {
					return fmt.Errorf("failover backup: %w", err)
				}
				next.BackupProfile = resolved
			}
		}
		if err := next.Validate(c.Connections[0].Profile, c.Connections[0].Relay); err != nil {
			return err
		}
		c.Connections[0].Failover = next
		return nil
	}); err != nil {
		return err
	}
	callReload(onReload)
	RenderLines("  " + termui.BadgeOK(fmt.Sprintf("Configured VPN failover: mode=%s threshold=%d cooldown=%ds auto_failback=%v",
		next.EffectiveMode(), next.EffectiveThreshold(), cooldown, next.AutoFailback)))
	return nil
}

func runVPNFailoverToggle(enabled bool, mgr *config.Manager, onReload func()) error {
	if err := mgr.Update(func(c *config.AmnisConfig) error {
		if len(c.Connections) == 0 {
			return errors.New("no active VPN connection configured")
		}
		if c.Connections[0].Failover == nil {
			if !enabled {
				return nil
			}
			c.Connections[0].Failover = &config.FailoverConfig{Mode: config.FailoverModeRelayFallback}
		}
		c.Connections[0].Failover.Enabled = enabled
		return c.Connections[0].Failover.Validate(c.Connections[0].Profile, c.Connections[0].Relay)
	}); err != nil {
		return err
	}
	callReload(onReload)
	state := "OFF"
	if enabled {
		state = "ON"
	}
	RenderLines("  " + termui.BadgeOK("VPN auto-failover set to "+state))
	return nil
}

func renderVPNFailoverStatus(fo *config.FailoverConfig) error {
	lines := []string{termui.Section("", "VPN AUTO-FAILOVER POLICY")}
	if fo == nil {
		lines = append(lines, "  "+termui.Gray("Not configured (run 'amnis vpn failover set --mode ...')."))
		RenderLines(lines...)
		return nil
	}
	badge := termui.Gray("DISABLED")
	if fo.Enabled {
		badge = termui.BadgeOK("ENABLED")
	}
	lines = append(lines,
		termui.KV("State", badge),
		termui.KV("Mode", fo.EffectiveMode()),
		termui.KV("Fail Threshold", fmt.Sprintf("%d consecutive failures", fo.EffectiveThreshold())),
		termui.KV("Cooldown", fo.EffectiveCooldown().String()),
		termui.KV("Auto-Failback", fmt.Sprintf("%v (every %s)", fo.AutoFailback, fo.EffectiveFailbackInterval())),
	)
	if fo.BackupProfile != "" {
		lines = append(lines, termui.KV("Backup Profile", fo.BackupProfile))
	}
	RenderLines(lines...)
	return nil
}
