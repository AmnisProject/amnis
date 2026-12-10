// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// ErrSetupAborted indicates the user exited the setup wizard early.
var ErrSetupAborted = errors.New("setup cancelled by user")

// SetupWizard orchestrates the zero-latency native CLI onboarding process.
type SetupWizard struct {
	ctx     context.Context
	client  rci.KeeneticClient
	store   *vpn.Store
	mgr     *config.Manager
	state   *SetupContext
	in      io.Reader
	out     io.Writer
	scanner *bufio.Scanner
}

// NewSetupWizard initializes the native ANSI setup wizard.
func NewSetupWizard(ctx context.Context, client rci.KeeneticClient, store *vpn.Store, mgr *config.Manager) *SetupWizard {
	return &SetupWizard{
		ctx:    ctx,
		client: client,
		store:  store,
		mgr:    mgr,
		state: &SetupContext{
			SelectedULMs: DefaultRecommendedULMs(),
			DisableIPv6:  true,
			ForceDoH:     true,
		},
		in:  os.Stdin,
		out: os.Stdout,
	}
}

// WithIO overrides the input and output streams (used in unit tests).
func (w *SetupWizard) WithIO(in io.Reader, out io.Writer) *SetupWizard {
	w.in = in
	w.out = out
	w.scanner = nil
	return w
}

// Run executes the 4-step interactive CLI setup wizard.
func (w *SetupWizard) Run() error {
	w.ensureScanner()
	writeln(w.out, Banner("AMNIS SETUP WIZARD", "Keenetic Policy Routing & AmneziaWG 3.1+ Core"))
	writeln(w.out, Gray("  Tip: Press Enter to accept [default] values, or type 'q' / Ctrl+C to cancel."))

	if err := w.runInteractiveAudit(); err != nil {
		return err
	}
	if err := w.runInteractiveVPN(); err != nil {
		return err
	}
	if err := w.runInteractiveULM(); err != nil {
		return err
	}
	return w.runInteractiveHardeningAndFinalize()
}

func (w *SetupWizard) ensureScanner() {
	if w.scanner == nil {
		w.scanner = bufio.NewScanner(w.in)
		w.scanner.Buffer(make([]byte, 64*1024), 512*1024)
	}
}

func (w *SetupWizard) readLine(prompt string) (string, error) {
	w.ensureScanner()
	if prompt != "" {
		_, _ = fmt.Fprint(w.out, prompt)
	}
	if !w.scanner.Scan() {
		if err := w.scanner.Err(); err != nil {
			return "", err
		}
		writeln(w.out)
		return "", ErrSetupAborted
	}
	line := StripBracketPaste(w.scanner.Text())
	lower := strings.ToLower(line)
	if lower == "q" || lower == "quit" || lower == "exit" || lower == "выход" {
		return "", ErrSetupAborted
	}
	return line, nil
}

func (w *SetupWizard) promptYesNo(label string, defaultYes bool) (bool, error) {
	hint := "[Y/n]"
	if !defaultYes {
		hint = "[y/N]"
	}
	for {
		line, err := w.readLine(fmt.Sprintf("  %s %s: ", label, Cyan(hint)))
		if err != nil {
			return false, err
		}
		if line == "" {
			return defaultYes, nil
		}
		switch strings.ToLower(line) {
		case "y", "yes", "1", "true", "д", "да":
			return true, nil
		case "n", "no", "0", "false", "н", "нет":
			return false, nil
		default:
			writeln(w.out, "  "+BadgeErr("Invalid input: please enter 'y' (yes) or 'n' (no)."))
		}
	}
}

func (w *SetupWizard) promptDefault(label, defVal string) (string, error) {
	line, err := w.readLine(fmt.Sprintf("  %s [%s]: ", label, Cyan(defVal)))
	if err != nil {
		return "", err
	}
	if line == "" {
		return defVal, nil
	}
	return line, nil
}

func (w *SetupWizard) discoverProfiles() []vpn.ProfileMeta {
	var list []vpn.ProfileMeta
	if w.store != nil {
		local, _ := w.store.List()
		list = append(list, local...)
	}
	if w.client != nil {
		ctx, cancel := context.WithTimeout(w.ctx, 5*time.Second)
		defer cancel()
		if ifaces, err := w.client.GetInterfaces(ctx); err == nil {
			for i := range ifaces {
				iface := &ifaces[i]
				if iface.Type == "Wireguard" || strings.Contains(iface.Description, "Amnis") {
					list = append(list, vpn.ProfileMeta{Name: iface.ID, Endpoint: "SYSTEM", Path: iface.ID})
				}
			}
		}
	}
	return list
}
