package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/api"
)

func runWebUI(args []string, app *App) error {
	if len(args) > 0 && isHelpFlag(args[0]) {
		renderLines(
			"Usage: amnis webui <status|enable|disable|passwd> [options]",
			"  status                        Show WebUI state, LAN URL, and QR code",
			"  enable [--port N] [--bind br] Enable LAN-only WebUI (prompts for password)",
			"  disable                       Disable WebUI (0 open ports, 0 extra RAM)",
			"  passwd                        Update WebUI admin password and revoke sessions",
		)
		return nil
	}
	cfg, mgr := app.config()
	if len(args) == 0 || args[0] == "status" {
		renderWebUIStatus(cfg, false)
		return nil
	}

	switch args[0] {
	case "enable":
		fs := flag.NewFlagSet("webui enable", flag.ContinueOnError)
		port := cfg.WebUI.EffectivePort()
		bind := cfg.WebUI.BindInterface
		fs.IntVar(&port, "port", port, "LAN TCP port (1024..65535)")
		fs.StringVar(&bind, "bind", bind, "LAN bridge interface (default: br-lan)")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		hash := cfg.WebUI.PasswordHash
		if hash == "" {
			var err error
			hash, err = promptNewWebUIPassword()
			if err != nil {
				return err
			}
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.Enabled = true
			c.WebUI.Port = port
			c.WebUI.BindInterface = strings.TrimSpace(bind)
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning(context.Background(), app)
		renderWebUIStatus(mgr.Get(), true)
		return nil

	case "disable":
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.Enabled = false
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning(context.Background(), app)
		renderLines("  " + badgeOK("WebUI disabled (0 open ports, 0 extra RAM)."))
		return nil

	case "passwd":
		hash, err := promptNewWebUIPassword()
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		restartIfDaemonRunning(context.Background(), app)
		renderLines("  " + badgeOK("WebUI admin password updated (all previous sessions revoked)."))
		return nil

	default:
		return fmt.Errorf("unknown webui subcommand: %s (expected status|enable|disable|passwd)", args[0])
	}
}

func promptNewWebUIPassword() (string, error) {
	for attempt := 1; attempt <= 3; attempt++ {
		p1, err := readPassword(os.Stdout, "  Enter new WebUI admin password (min 8 chars): ")
		if err != nil {
			return "", err
		}
		if len(p1) < 8 {
			renderLines("  " + badgeErr("Password must be at least 8 characters."))
			continue
		}
		p2, err := readPassword(os.Stdout, "  Confirm WebUI admin password: ")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			renderLines("  " + badgeErr("Passwords do not match. Please try again."))
			continue
		}
		return api.HashPassword(p1)
	}
	return "", errors.New("password setup aborted after 3 invalid attempts")
}

func renderWebUIStatus(cfg *config.AmnisConfig, showQR bool) {
	if cfg == nil || !cfg.WebUI.Enabled {
		renderLines(
			kvLine("WebUI", dimGray("DISABLED (0 open ports, 0 extra RAM)")),
			kvLine("Tip", "Run "+boldAmber("amnis webui enable")+" to activate"),
		)
		return
	}
	bridge := cfg.WebUI.BindInterface
	if bridge == "" {
		bridge = setup.NormalizeBridgeName(cfg.Network.AnchorInterface)
	}
	addr, addrErr := api.ResolveLANBindAddr(bridge, cfg.WebUI.EffectivePort())
	urlStr := fmt.Sprintf("http://%s/", addr)
	if addrErr != nil || addr == "" {
		urlStr = fmt.Sprintf("http://<router-lan-ip>:%d/ (bridge %s unresolved)", cfg.WebUI.EffectivePort(), bridge)
	}
	pwdState := badgeOK("configured")
	if cfg.WebUI.PasswordHash == "" {
		pwdState = badgeWarn("NOT SET (run 'amnis webui passwd')")
	}
	renderLines(
		kvLine("WebUI", badgeOK("ENABLED")),
		kvLine("URL", boldCyan(urlStr)),
		kvLine("Password", pwdState),
	)
	if showQR && addrErr == nil && addr != "" {
		if qrStr, err := renderQR(urlStr); err == nil {
			renderLines("")
			_, _ = fmt.Fprint(os.Stdout, qrStr)
		}
	}
}
