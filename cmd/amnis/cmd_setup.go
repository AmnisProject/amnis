// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/api"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/tui"
	"github.com/AmnisProject/amnis/internal/platform/webui"
)

func isDaemonCommand(cmdArgs []string) bool {
	if len(cmdArgs) == 0 || cmdArgs[0] != "start" {
		return false
	}
	return shouldRunStartForeground(cmdArgs[1:])
}

// runSetup launches the interactive ANSI onboarding wizard or applies a JSON preset.
func runSetup(ctx context.Context, client rci.KeeneticClient, store *vpn.Store, mgr *config.Manager, l *logger.Logger, args []string) error {
	setupCmd := flag.NewFlagSet("setup", flag.ContinueOnError)
	var presetPath string
	var stdinJSON, useWebUI, useCLI bool
	setupCmd.StringVar(&presetPath, "preset", "", "Path to JSON setup preset")
	setupCmd.BoolVar(&stdinJSON, "stdin-json", false, "Read setup preset from stdin")
	setupCmd.BoolVar(&useWebUI, "webui", false, "Launch Web UI setup wizard directly")
	setupCmd.BoolVar(&useCLI, "cli", false, "Launch Terminal CLI setup wizard directly")
	if err := setupCmd.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	if presetPath != "" || stdinJSON {
		var preset tui.SetupPreset
		var err error
		if stdinJSON {
			err = json.NewDecoder(os.Stdin).Decode(&preset)
		} else {
			preset, err = tui.LoadPresetFromFile(presetPath)
		}
		if err != nil {
			return fmt.Errorf("setup: failed to load preset: %w", err)
		}
		if preset.SplitWiFiSSID != "" && client != nil {
			br, provErr := client.ProvisionSplitWiFiSegment(ctx, rci.SplitWiFiConfig{
				BridgeID:   preset.Bridge,
				SSID:       preset.SplitWiFiSSID,
				Password:   preset.SplitWiFiPassword,
				SubnetCIDR: preset.SplitWiFiSubnet,
			})
			if provErr != nil {
				return fmt.Errorf("setup: failed to provision Split Wi-Fi segment: %w", provErr)
			}
			if br != "" {
				preset.Bridge = br
			}
		}
		return tui.RunPresetSetup(ctx, &preset, mgr, l)
	}

	if !useCLI && !useWebUI {
		choice, err := promptSetupInterfaceMode()
		if err != nil {
			if errors.Is(err, tui.ErrSetupAborted) {
				renderSetupMessage(tui.Orange("\n  Setup cancelled. No changes were written."))
				return nil
			}
			return err
		}
		useWebUI = choice == "webui"
	}

	if useWebUI {
		l.Info("starting WebUI setup wizard", "op", "setup")
		return runWebSetupWizard(ctx, client, store, mgr, l)
	}

	l.Info("starting interactive setup wizard", "op", "setup")
	wizard := tui.NewSetupWizard(ctx, client, store, mgr)
	if err := wizard.Run(); err != nil {
		if errors.Is(err, tui.ErrSetupAborted) {
			renderSetupMessage(tui.Orange("\n  Setup cancelled."))
			return nil
		}
		return fmt.Errorf("setup wizard failed: %w", err)
	}
	return nil
}

func readLineUnbuffered(r io.Reader) (string, error) {
	var buf []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n > 0 {
			if b[0] == '\n' {
				return string(buf), nil
			}
			if b[0] != '\r' {
				buf = append(buf, b[0])
			}
		}
		if err != nil {
			if len(buf) > 0 && errors.Is(err, io.EOF) {
				return string(buf), nil
			}
			return "", err
		}
	}
}

func promptSetupInterfaceMode() (string, error) {
	renderSetupMessage(tui.Banner("AMNIS DUAL SETUP", "Choose your preferred configuration interface"))
	renderSetupMessage("  [1] " + tui.BoldAmber("Terminal CLI Wizard") + "  " + tui.Gray("(zero extra RAM, WebUI stays disabled) [default]"))
	renderSetupMessage("  [2] " + tui.BoldCyan("Web-UI Setup Wizard") + "  " + tui.Gray("(opens one-time LAN browser setup link)"))
	renderSetupMessage("")

	for {
		renderWebUIPrompt("  Select interface [1/2]: ")
		line, err := readLineUnbuffered(os.Stdin)
		if err != nil {
			return "", tui.ErrSetupAborted
		}
		ans := strings.ToLower(tui.StripBracketPaste(line))
		switch ans {
		case "", "1", "cli":
			return "cli", nil
		case "2", "web", "webui":
			return "webui", nil
		case "q", "quit", "exit", "выход":
			return "", tui.ErrSetupAborted
		default:
			renderSetupMessage("  " + tui.BadgeErr("Invalid choice: enter 1 (CLI), 2 (Web-UI), or 'q' to cancel."))
		}
	}
}

func renderSetupMessage(msg string) { _, _ = fmt.Fprintln(os.Stdout, msg) }

func runWebSetupWizard(ctx context.Context, client rci.KeeneticClient, store *vpn.Store, mgr *config.Manager, l *logger.Logger) error {
	return cli.RunWebSetupWizard(ctx, &api.Deps{
		ConfigMgr:     mgr,
		VPNStore:      store,
		Platform:      newKeeneticPlatformAPI(client),
		SetupSvc:      newSetupServiceForCLI(mgr, l),
		StaticHandler: webui.Handler(),
		PIDFile:       resolvePIDFile(),
		Version:       version,
		Log:           l,
	})
}
