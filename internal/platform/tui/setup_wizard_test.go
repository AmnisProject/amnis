// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/network"
)

func TestStripBracketPasteAndKVAlignment(t *testing.T) {
	t.Parallel()
	if got := StripBracketPaste("\x1b[200~vpn://AAA\x1b[201~"); got != "vpn://AAA" {
		t.Fatalf("expected vpn://AAA, got %q", got)
	}
	// Bracketed non-paste strings like [Interface] must stay intact.
	if got := StripBracketPaste("[Interface]"); got != "[Interface]" {
		t.Fatalf("expected [Interface] untouched, got %q", got)
	}
	line := KV("Daemon", "OK")
	if !strings.Contains(line, "Daemon:") || !strings.Contains(line, "OK") {
		t.Fatalf("unexpected KV output: %q", line)
	}
}

func TestBannerStatusRendering(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	cfg := config.Default()
	cfg.Connections = []config.ActiveConnection{
		{
			ID:        "default",
			Profile:   "nl-proxy.conf",
			Interface: "awg0",
			Enabled:   true,
			RouteID:   1,
			Relay:     &config.RelayConfig{Enabled: true, Host: "203.0.113.50", Port: 62000},
		},
	}
	RenderStatus(&buf, cfg, StatusOptions{})
	out := buf.String()
	if !strings.Contains(out, "AMNIS SENTINEL STATUS") || !strings.Contains(out, "nl-proxy.conf") || !strings.Contains(out, "203.0.113.50:62000") {
		t.Fatalf("unexpected status output: %s", out)
	}
}

func TestInteractiveWizard_RetryOnInvalidInputsAndPasteVPN(t *testing.T) {
	t.Parallel()
	l := logger.NewDiscard()
	guard := network.NewAstGuard(l, network.NewDefaultPolicy())
	store := vpn.NewStore(t.TempDir(), guard, l)

	validINI := "[Interface]\nPrivateKey = dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA=\nAddress = 10.8.1.2/32\nHeaderProtectionKey = dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=\n[Peer]\nPublicKey = dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA=\nEndpoint = 198.51.100.10:51820\nAllowedIPs = 0.0.0.0/0\n"
	if _, err := store.Add("existing", []byte(validINI)); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	inputs := strings.Join([]string{
		"99",                   // Invalid segment choice -> re-prompts
		"1",                    // Valid segment choice (Main Home LAN)
		"99",                   // Invalid profile index -> re-prompts
		"vpn://bad_base64_str", // Invalid vpn:// link -> re-prompts
		"1",                    // Valid profile index
		"y",                    // Enable Cascade Relay
		"bad-relay",            // Invalid relay endpoint -> re-prompts
		"203.0.113.50:62000",   // Valid relay endpoint
		"99",                   // Invalid ULM index -> re-prompts
		"1,6",                  // Valid ULM indices
		"maybe",                // Invalid Yes/No -> re-prompts
		"д",                    // Valid Russian Yes
	}, "\n") + "\n"

	var out bytes.Buffer
	w := NewSetupWizard(context.Background(), nil, store, config.NewManager(l)).WithIO(strings.NewReader(inputs), &out)

	if err := w.runInteractiveAudit(); err != nil {
		t.Fatalf("runInteractiveAudit failed: %v", err)
	}
	if err := w.runInteractiveVPN(); err != nil {
		t.Fatalf("runInteractiveVPN failed: %v", err)
	}
	if w.state.Relay == nil || !w.state.Relay.Enabled || w.state.Relay.Endpoint() != "203.0.113.50:62000" {
		t.Fatalf("expected Cascade Relay 203.0.113.50:62000, got %+v", w.state.Relay)
	}
	if err := w.runInteractiveULM(); err != nil {
		t.Fatalf("runInteractiveULM failed: %v", err)
	}
	yes, err := w.promptYesNo("Disable IPv6?", false)
	if err != nil || !yes {
		t.Fatalf("promptYesNo failed: yes=%v err=%v", yes, err)
	}

	rendered := out.String()
	for _, want := range []string{"Invalid choice:", "Invalid profile:", "Invalid relay:", "Invalid selection:", "Invalid input:"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("expected error prompt %q in output, got:\n%s", want, rendered)
		}
	}
}

func TestANSI_BoldLightSafeAndBannerClamped80Cols(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("TERM", "xterm-256color")

	bold := Bold("Amnis")
	if strings.Contains(bold, "38;5;255") {
		t.Fatalf("Bold() must not force white fg (invisible on light terminals), got %q", bold)
	}
	if !strings.Contains(bold, "\033[1m") {
		t.Fatalf("expected ANSI bold sequence, got %q", bold)
	}

	t.Setenv("NO_COLOR", "1")
	t.Setenv("FORCE_COLOR", "")
	banner := Banner("AMNIS DOCTOR", "5-Stage Live Self-Test (Daemon · AWG 3.1+ · PBR · DNS · Egress · Extra Long Text)")
	for _, line := range strings.Split(banner, "\n") {
		if n := len([]rune(line)); n > 80 {
			t.Errorf("banner line exceeds 80 cols (%d): %q", n, line)
		}
	}
}

func TestApplyULMSelection_DeltaAddRemovePreservesDefaults(t *testing.T) {
	t.Parallel()
	w := NewSetupWizard(context.Background(), nil, nil, nil)
	mp := groupMarketplaceByCategory(ULMMarketplace())
	initialCount := len(w.state.SelectedULMs)
	if initialCount < 2 {
		t.Fatalf("expected default selected ULMs, got %d", initialCount)
	}

	// Find one unselected and one selected item.
	addIdx, remIdx := -1, -1
	for i, item := range mp {
		if !w.state.SelectedULMs[item.ID] && addIdx < 0 {
			addIdx = i + 1
		}
		if w.state.SelectedULMs[item.ID] && remIdx < 0 {
			remIdx = i + 1
		}
	}
	if addIdx < 0 || remIdx < 0 {
		t.Fatalf("could not find add/remove candidates in catalog")
	}
	if !w.applyULMSelection("+"+string(rune('0'+addIdx/10))+string(rune('0'+addIdx%10)), mp) && addIdx >= 10 {
		t.Fatalf("failed delta add +%d", addIdx)
	}
	// Re-init and verify clean +N,-M syntax.
	w = NewSetupWizard(context.Background(), nil, nil, nil)
	if !w.applyULMSelection("+"+itoa(addIdx)+",-"+itoa(remIdx), mp) {
		t.Fatalf("delta selection failed")
	}
	if !w.state.SelectedULMs[mp[addIdx-1].ID] {
		t.Errorf("expected item %d added", addIdx)
	}
	if w.state.SelectedULMs[mp[remIdx-1].ID] {
		t.Errorf("expected item %d removed", remIdx)
	}
	if len(w.state.SelectedULMs) != initialCount {
		t.Errorf("expected %d lists (+1 -1), got %d", initialCount, len(w.state.SelectedULMs))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestANSI_LightSafeBoldAndBannerClamp(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "1")

	if got := Bold("hello"); strings.Contains(got, "38;5;255") {
		t.Fatalf("Bold() must not hardcode white foreground (invisible on light terminals): %q", got)
	}
	b := Banner("AMNIS DOCTOR", "Very long subtitle that previously overflowed standard 80-column SSH terminals easily")
	for _, ln := range strings.Split(b, "\n") {
		// Strip ANSI escapes before counting visible runes.
		plain := stripANSIForTest(ln)
		if len([]rune(plain)) > 78 {
			t.Errorf("banner line exceeds 78 cols (%d): %q", len([]rune(plain)), plain)
		}
	}
}

func TestULMSelection_DeltaAddRemovePreservesDefaults(t *testing.T) {
	t.Parallel()
	w := NewSetupWizard(context.Background(), nil, nil, nil)
	mp := groupMarketplaceByCategory(ULMMarketplace())
	initialCount := len(w.state.SelectedULMs)
	if initialCount < 2 {
		t.Fatalf("expected default ULM selection, got %d", initialCount)
	}
	// Find an unselected item and add it with +N.
	addIdx := -1
	for i, item := range mp {
		if !w.state.SelectedULMs[item.ID] {
			addIdx = i + 1
			break
		}
	}
	if addIdx == -1 {
		t.Skip("all marketplace items enabled by default")
	}
	if !w.applyULMSelection("+1", mp) {
		t.Fatal("expected +1 delta selection to succeed")
	}
	if len(w.state.SelectedULMs) < initialCount {
		t.Fatalf("delta +N wiped defaults: had %d, now %d", initialCount, len(w.state.SelectedULMs))
	}
	if !w.applyULMSelection("-1", mp) {
		t.Fatal("expected -1 delta selection to succeed")
	}
	if w.state.SelectedULMs[mp[0].ID] {
		t.Fatalf("expected item 1 (%s) removed by -1", mp[0].ID)
	}
}

func stripANSIForTest(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
