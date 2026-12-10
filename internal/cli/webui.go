// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/termui"
)

// RunWebUI manages opt-in LAN-only WebUI enablement, password hashing, and status display.
func RunWebUI(args []string, cfg *config.AmnisConfig, mgr *config.Manager, onReload func()) error {
	if len(args) > 0 && IsHelpFlag(args[0]) {
		RenderLines(
			"Usage: amnis webui <status|enable|disable|passwd> [options]",
			"  status                        Show WebUI state, LAN URL, and QR code",
			"  enable [--port N] [--bind br] Enable LAN-only WebUI (prompts for password on first use)",
			"  disable                       Disable WebUI (0 open ports, 0 extra RAM)",
			"  passwd                        Update WebUI admin password and revoke active sessions",
		)
		return nil
	}
	if len(args) == 0 || args[0] == "status" {
		RenderWebUIStatus(cfg, false)
		return nil
	}

	switch args[0] {
	case "enable":
		fs := flag.NewFlagSet("webui enable", flag.ContinueOnError)
		port := cfg.WebUI.EffectivePort()
		bind := cfg.WebUI.BindInterface
		fs.IntVar(&port, "port", port, "LAN TCP port (1024..65535)")
		fs.StringVar(&bind, "bind", bind, "LAN bridge interface (default: anchor_interface)")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		hash := cfg.WebUI.PasswordHash
		if hash == "" {
			var err error
			hash, err = PromptNewWebUIPassword()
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
		callReload(onReload)
		RenderWebUIStatus(mgr.Get(), true)
		return nil

	case "disable":
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.Enabled = false
			return nil
		}); err != nil {
			return err
		}
		callReload(onReload)
		RenderLines("  " + termui.BadgeOK("WebUI disabled (0 open ports, 0 extra RAM)."))
		return nil

	case "passwd":
		hash, err := PromptNewWebUIPassword()
		if err != nil {
			return err
		}
		if err := mgr.Update(func(c *config.AmnisConfig) error {
			c.WebUI.PasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		callReload(onReload)
		RenderLines("  " + termui.BadgeOK("WebUI admin password updated (all previous sessions revoked)."))
		return nil

	default:
		return fmt.Errorf("unknown webui subcommand: %s (expected status|enable|disable|passwd)", args[0])
	}
}

// PromptNewWebUIPassword interactively prompts and hashes a >=8-char WebUI admin password.
func PromptNewWebUIPassword() (string, error) {
	for attempt := 1; attempt <= 3; attempt++ {
		p1, err := termui.ReadPassword(os.Stdout, "  Enter new WebUI admin password (min 8 chars): ")
		if err != nil {
			return "", err
		}
		if len(p1) < 8 {
			RenderLines("  " + termui.BadgeErr("Password must be at least 8 characters."))
			continue
		}
		p2, err := termui.ReadPassword(os.Stdout, "  Confirm WebUI admin password: ")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			RenderLines("  " + termui.BadgeErr("Passwords do not match. Please try again."))
			continue
		}
		return api.HashPassword(p1)
	}
	return "", errors.New("password setup aborted after 3 invalid attempts")
}

// RenderWebUIStatus displays current WebUI enablement, LAN URL, password status, and optional QR.
func RenderWebUIStatus(cfg *config.AmnisConfig, showQR bool) {
	if cfg == nil || !cfg.WebUI.Enabled {
		RenderLines(
			termui.KV("WebUI", termui.Gray("DISABLED (0 open ports, 0 extra RAM)")),
			termui.KV("Tip", "Run "+termui.BoldAmber("amnis webui enable")+" to activate"),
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
	pwdState := termui.BadgeOK("configured")
	if cfg.WebUI.PasswordHash == "" {
		pwdState = termui.BadgeWarn("NOT SET (run 'amnis webui passwd')")
	}
	RenderLines(
		termui.KV("WebUI", termui.BadgeOK("ENABLED")),
		termui.KV("URL", termui.BoldCyan(urlStr)),
		termui.KV("Password", pwdState),
	)
	if showQR && addrErr == nil && addr != "" {
		if qrStr, err := termui.RenderQR(urlStr); err == nil {
			termui.Writeln(os.Stdout)
			termui.Writef(os.Stdout, "%s", qrStr)
		}
	}
}

// RunWebSetupWizard launches a temporary one-time-token LAN WebUI setup wizard with QR output.
func RunWebSetupWizard(ctx context.Context, deps *api.Deps) error {
	doneCh := make(chan struct{}, 1)
	cp := *deps
	cp.SetupMode = true
	cp.OnSetupDone = func() {
		select {
		case doneCh <- struct{}{}:
		default:
		}
	}

	srv := api.NewServer(&cp)
	token, err := srv.Auth().IssueSetupToken()
	if err != nil {
		return fmt.Errorf("webui setup: failed to issue token: %w", err)
	}
	if err := srv.Start(ctx); err != nil {
		return fmt.Errorf("webui setup: %w (hint: stop existing daemon or use --preset)", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(shutCtx)
	}()

	url := fmt.Sprintf("http://%s/?setup=%s", srv.ListenAddr(), token)
	termui.Writeln(os.Stdout, termui.Banner("AMNIS WEB-UI SETUP", "One-time LAN setup link (expires in 30 minutes)"))
	termui.Writef(os.Stdout, "  Open in your browser or scan QR on your phone:\n\n    %s\n\n", termui.BoldCyan(url))
	if qrStr, qErr := termui.RenderQR(url); qErr == nil {
		termui.Writef(os.Stdout, "%s\n", qrStr)
	}
	termui.Writeln(os.Stdout, termui.Gray("  Waiting for setup completion in browser... Press Ctrl+C to cancel."))

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ttl := time.NewTimer(30 * time.Minute)
	defer ttl.Stop()

	select {
	case <-doneCh:
		// Wait briefly for HTTP 200 flush, then stop setup server BEFORE starting daemon to avoid EADDRINUSE.
		time.Sleep(300 * time.Millisecond)
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Stop(shutCtx)
		cancel()
		if cp.SetupSvc != nil {
			if err := cp.SetupSvc.StartService(ctx); err != nil {
				return fmt.Errorf("webui setup: start service failed: %w", err)
			}
		}
		RenderLines(
			"\n  "+termui.BadgeOK("WebUI Setup Complete! Amnis is now running."),
			"  Run "+termui.BoldAmber("amnis status")+" or "+termui.BoldCyan("amnis webui status")+" to verify.",
		)
		return nil
	case <-ttl.C:
		RenderLines("\n  " + termui.BadgeWarn("One-time setup link expired after 30 minutes. Run 'amnis setup --webui' to generate a new link."))
		return nil
	case <-sigCtx.Done():
		RenderLines("\n  " + termui.Orange("WebUI setup cancelled."))
		return nil
	}
}
