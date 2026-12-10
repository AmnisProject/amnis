// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func (w *SetupWizard) runInteractiveVPN() error {
	writeln(w.out, Section("[2/4]", "AMNEZIAWG 3.1+ MODE A PROFILE"))
	profiles := w.discoverProfiles()

	selected := false
	if len(profiles) > 0 {
		writeln(w.out, "  "+Bold("Discovered VPN profiles:"))
		for i, p := range profiles {
			tag := Cyan("[FILE]")
			if p.Endpoint == "SYSTEM" {
				tag = Orange("[SYS ]")
			}
			writef(w.out, "    %s %s %s\n", BoldCyan(fmt.Sprintf("[%d]", i+1)), tag, Bold(p.Name))
		}
		writef(w.out, "    %s Paste a new AmneziaWG 3.1+ %s key or %s config\n", BoldCyan("[n]"), Cyan("vpn://"), Cyan("[Interface]"))

		for {
			ans, err := w.promptDefault("Select profile number or 'n' to paste new", "1")
			if err != nil {
				return err
			}
			trimmed := StripBracketPaste(ans)
			if isDirectVPNSource(trimmed) {
				if importErr := w.importAndSelectVPN(trimmed); importErr != nil {
					writef(w.out, "  %s %v\n", BadgeErr("Invalid profile:"), importErr)
					continue
				}
				selected = true
				break
			}
			if isNewProfileChoice(trimmed) {
				break
			}
			idx, convErr := strconv.Atoi(trimmed)
			if convErr == nil && idx >= 1 && idx <= len(profiles) {
				p := profiles[idx-1]
				w.state.SelectedProfile = &p
				writef(w.out, "  %s %s\n", BadgeOK("Selected profile:"), p.Name)
				selected = true
				break
			}
			writef(w.out, "  %s Enter 1..%d, 'n' to paste new, or paste a vpn:// link.\n",
				BadgeErr("Invalid choice:"), len(profiles))
		}
	} else {
		writeln(w.out, Gray("  No existing VPN profiles found in configured profiles directory."))
	}

	if !selected {
		if err := w.promptPasteVPNLoop(); err != nil {
			return err
		}
	}
	return w.promptOptionalRelay()
}

func (w *SetupWizard) promptOptionalRelay() error {
	if w.state.SelectedProfile == nil || w.state.SelectedProfile.Endpoint == "SYSTEM" {
		return nil
	}
	if w.state.Relay != nil && w.state.Relay.Endpoint() != "" {
		writef(w.out, "  %s %s (from vpn:// link)\n", BadgeOK("Detected Cascade Relay:"), w.state.Relay.Endpoint())
		keep, err := w.promptYesNo("Keep detected Cascade Relay for this connection", true)
		if err != nil {
			return err
		}
		w.state.Relay.Enabled = keep
		return nil
	}
	useRelay, err := w.promptYesNo("Connect via a Cascade Relay (UDP forwarder)", false)
	if err != nil || !useRelay {
		return err
	}
	for {
		raw, err := w.readLine(fmt.Sprintf("  Relay endpoint host:port (e.g. %s): ", Cyan("203.0.113.50:62000")))
		if err != nil {
			return err
		}
		relay, parseErr := config.ParseRelayEndpoint(raw)
		if parseErr != nil {
			writef(w.out, "  %s %v\n", BadgeErr("Invalid relay:"), parseErr)
			continue
		}
		w.state.Relay = relay
		writef(w.out, "  %s %s\n", BadgeOK("Cascade Relay enabled:"), relay.Endpoint())
		return nil
	}
}

func isDirectVPNSource(s string) bool {
	return strings.HasPrefix(s, "vpn://") ||
		strings.Contains(s, "[Interface]") ||
		strings.HasPrefix(s, "/") ||
		strings.HasPrefix(s, "./") ||
		strings.HasPrefix(s, "https://") ||
		strings.HasSuffix(strings.ToLower(s), ".conf")
}

func isNewProfileChoice(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "n", "new", "i", "т", "н", "ш":
		return true
	}
	return false
}

func (w *SetupWizard) promptPasteVPNLoop() error {
	for {
		writeln(w.out)
		writef(w.out, "  Paste your %s link, %s block, or %s path:\n",
			BoldAmber("vpn://"), BoldAmber("[Interface]"), BoldCyan("/path/to/file.conf"))
		line, err := w.readLine("  " + BoldAmber("> "))
		if err != nil {
			return err
		}
		if line == "" {
			continue
		}
		if err := w.importAndSelectVPN(line); err != nil {
			if errors.Is(err, ErrSetupAborted) {
				return err
			}
			writef(w.out, "  %s %v\n", BadgeErr("Invalid profile:"), err)
			continue
		}
		return nil
	}
}

func (w *SetupWizard) importAndSelectVPN(firstChunk string) error {
	raw := StripBracketPaste(firstChunk)
	if strings.Contains(raw, "[Interface]") && !strings.Contains(strings.ToLower(raw), "endpoint") {
		writeln(w.out, Gray("  (Reading multi-line [Interface] config — press Enter twice when finished, or 'q' to cancel)"))
		lines := []string{raw}
		emptyStreak := 0
		for w.scanner.Scan() {
			next := StripBracketPaste(w.scanner.Text())
			lower := strings.ToLower(next)
			if lower == "q" || lower == "quit" || lower == "exit" || lower == "выход" {
				return ErrSetupAborted
			}
			if next == "" {
				emptyStreak++
				if strings.Contains(strings.ToLower(strings.Join(lines, "\n")), "endpoint") || emptyStreak >= 2 {
					break
				}
				lines = append(lines, next)
				continue
			}
			emptyStreak = 0
			lines = append(lines, next)
		}
		raw = strings.Join(lines, "\n")
	}
	if w.store == nil {
		w.state.SelectedProfile = &vpn.ProfileMeta{Name: "imported.conf", Endpoint: "IMPORTED", Path: "imported.conf"}
		return nil
	}
	fn, err := w.store.AddFromSource(w.ctx, "imported", raw)
	if err != nil {
		return err
	}
	if parsed, pErr := parsers.Parse(raw, nil); pErr == nil && parsed.RelayHost != "" && parsed.RelayPort > 0 {
		w.state.Relay = &config.RelayConfig{
			Enabled: true,
			Host:    parsed.RelayHost,
			Port:    parsed.RelayPort,
		}
	}
	w.state.SelectedProfile = &vpn.ProfileMeta{Name: fn, Endpoint: "IMPORTED", Path: fn}
	writef(w.out, "  %s %s (AmneziaWG 3.1+ Mode A verified)\n", BadgeOK("Imported profile:"), fn)
	return nil
}
