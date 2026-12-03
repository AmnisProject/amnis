package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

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
		raw, err := store.Get(bp)
		if err != nil {
			l.Warn("failover backup profile unavailable; continuing without backup slot",
				slog.String(logger.KeyPath, bp),
				slog.Any(logger.KeyError, err))
		} else if parsed, pErr := parsers.Parse(string(raw), l.Logger); pErr != nil {
			l.Warn("failed to parse failover backup profile",
				slog.String(logger.KeyPath, bp),
				slog.Any(logger.KeyError, pErr))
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

func runVPNFailover(args []string, cfg *config.AmnisConfig, mgr *config.Manager) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis vpn failover <status|set|on|off|clear> [options]",
			"  status [--json]                     Show configured VPN failover policy",
			"  set --mode <relay_fallback|backup_profile|both> [--backup name] [--threshold N] [--cooldown S] [--auto-failback]",
			"  on | off | clear                    Enable, disable, or clear failover on primary connection",
		)
		return nil
	}
	wantJSON := hasFlag(args, "--json")
	if len(args) == 0 || args[0] == "status" || (len(args) == 1 && wantJSON) {
		var fo *config.FailoverConfig
		if cfg != nil && len(cfg.Connections) > 0 {
			fo = cfg.Connections[0].Failover
		}
		if wantJSON {
			if fo == nil {
				fo = &config.FailoverConfig{}
			}
			return writeJSON(os.Stdout, fo)
		}
		return renderVPNFailoverStatus(fo)
	}

	switch args[0] {
	case "set":
		return runVPNFailoverSet(args[1:], mgr)
	case "on", "enable":
		return runVPNFailoverToggle(true, mgr)
	case "off", "disable":
		return runVPNFailoverToggle(false, mgr)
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
		restartIfDaemonRunning()
		renderLines("  " + tui.BadgeOK("Cleared VPN auto-failover configuration"))
		return nil
	default:
		return fmt.Errorf("unknown failover command: %s (expected status|set|on|off|clear)", args[0])
	}
}

func runVPNFailoverSet(args []string, mgr *config.Manager) error {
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
		if err := next.Validate(c.Connections[0].Profile, c.Connections[0].Relay); err != nil {
			return err
		}
		c.Connections[0].Failover = next
		return nil
	}); err != nil {
		return err
	}
	restartIfDaemonRunning()
	renderLines("  " + tui.BadgeOK(fmt.Sprintf("Configured VPN failover: mode=%s threshold=%d cooldown=%ds auto_failback=%v",
		next.EffectiveMode(), next.EffectiveThreshold(), cooldown, next.AutoFailback)))
	return nil
}

func runVPNFailoverToggle(enabled bool, mgr *config.Manager) error {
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
	restartIfDaemonRunning()
	state := "OFF"
	if enabled {
		state = "ON"
	}
	renderLines("  " + tui.BadgeOK("VPN auto-failover set to "+state))
	return nil
}

func renderVPNFailoverStatus(fo *config.FailoverConfig) error {
	lines := []string{tui.Section("", "VPN AUTO-FAILOVER POLICY")}
	if fo == nil {
		lines = append(lines, "  "+tui.Gray("Not configured (run 'amnis vpn failover set --mode ...')."))
		renderLines(lines...)
		return nil
	}
	badge := tui.Gray("DISABLED")
	if fo.Enabled {
		badge = tui.BadgeOK("ENABLED")
	}
	lines = append(lines,
		tui.KV("State", badge),
		tui.KV("Mode", fo.EffectiveMode()),
		tui.KV("Fail Threshold", fmt.Sprintf("%d consecutive failures", fo.EffectiveThreshold())),
		tui.KV("Cooldown", fo.EffectiveCooldown().String()),
		tui.KV("Auto-Failback", fmt.Sprintf("%v (every %s)", fo.AutoFailback, fo.EffectiveFailbackInterval())),
	)
	if fo.BackupProfile != "" {
		lines = append(lines, tui.KV("Backup Profile", fo.BackupProfile))
	}
	renderLines(lines...)
	return nil
}
