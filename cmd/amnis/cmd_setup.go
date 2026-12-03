package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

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
	var stdinJSON bool
	var useWebUI bool
	var useCLI bool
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

func renderSetupMessage(msg string) {
	_, _ = fmt.Fprintln(os.Stdout, msg)
}

func runWebSetupWizard(ctx context.Context, client rci.KeeneticClient, store *vpn.Store, mgr *config.Manager, l *logger.Logger) error {
	doneCh := make(chan struct{}, 1)
	srv := api.NewServer(&api.Deps{
		ConfigMgr:     mgr,
		VPNStore:      store,
		Platform:      newKeeneticPlatformAPI(client),
		SetupSvc:      newSetupServiceForCLI(mgr, l),
		StaticHandler: webui.Handler(),
		PIDFile:       resolvePIDFile(),
		Version:       version,
		SetupMode:     true,
		OnSetupDone: func() {
			select {
			case doneCh <- struct{}{}:
			default:
			}
		},
		Log: l,
	})
	token, err := srv.Auth().IssueSetupToken()
	if err != nil {
		return fmt.Errorf("webui setup: failed to issue token: %w", err)
	}
	if err := srv.Start(ctx); err != nil {
		return fmt.Errorf("webui setup: %w (hint: stop existing daemon or run 'amnis setup --cli')", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Stop(shutCtx)
	}()

	url := fmt.Sprintf("http://%s/?setup=%s", srv.ListenAddr(), token)
	renderWebUISetupBanner(url)

	sigCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	ttl := time.NewTimer(30 * time.Minute)
	defer ttl.Stop()

	select {
	case <-doneCh:
		time.Sleep(500 * time.Millisecond)
		renderWebUIMessage("\n  " + tui.BadgeOK("WebUI Setup Complete! Amnis is now running."))
		renderWebUIMessage("  Run " + tui.BoldAmber("amnis status") + " or " + tui.BoldCyan("amnis webui status") + " to verify.")
		return nil
	case <-ttl.C:
		renderWebUIMessage("\n  " + tui.BadgeWarn("One-time setup link expired after 30 minutes. Run 'amnis setup --webui' to generate a new link."))
		return nil
	case <-sigCtx.Done():
		renderWebUIMessage("\n  " + tui.Orange("WebUI setup cancelled."))
		return nil
	}
}

func renderWebUISetupBanner(url string) {
	fmt.Println(tui.Banner("AMNIS WEB-UI SETUP", "One-time LAN setup link (expires in 30 minutes)"))
	fmt.Printf("  Open in your browser or scan QR on your phone:\n\n    %s\n\n", tui.BoldCyan(url))
	if qrStr, err := tui.RenderQR(url); err == nil {
		fmt.Print(qrStr)
		fmt.Println()
	}
	fmt.Println(tui.Gray("  Waiting for setup completion in browser... Press Ctrl+C to cancel."))
}
