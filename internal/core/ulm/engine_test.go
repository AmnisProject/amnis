// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"fmt"
	"log/slog"
	"os"
	"testing"
)

func TestRadixEngine(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	engine := NewRadixEngine(logger)

	// Подготовка данных
	rules := []struct {
		domain string
		id     RouteID
	}{
		{"google.com", 1},
		{"youtube.com", 1},
		{"api.google.com", 2}, // Более специфичное правило
		{"apple.co.uk", 3},
	}

	for _, r := range rules {
		engine.Add(r.domain, r.id)
	}

	// Тест-кейсы
	tests := []struct {
		input     string
		wantID    RouteID
		wantFound bool
	}{
		{"google.com", 1, true},
		{"www.google.com", 1, true},
		{"api.google.com", 2, true},
		{"v3.api.google.com", 2, true},
		{"youtube.com", 1, true},
		{"m.youtube.com", 1, true},
		{"apple.co.uk", 3, true},
		{"store.apple.co.uk", 3, true},
		{"bing.com", RouteBypass, false},
		{"fakegoogle.com", RouteBypass, false},
		{"", RouteBypass, false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			id, found := engine.Match(tt.input)
			if id != tt.wantID || found != tt.wantFound {
				t.Errorf("Match(%q) = (%v, %v), want (%v, %v)",
					tt.input, id, found, tt.wantID, tt.wantFound)
			}
		})
	}
}

func TestRadixEngine_Clear(t *testing.T) {
	engine := NewRadixEngine(nil)
	engine.Add("test.com", 1)

	if _, found := engine.Match("test.com"); !found {
		t.Fatal("expected to find test.com before clear")
	}

	engine.Clear()

	if _, found := engine.Match("test.com"); found {
		t.Fatal("expected NOT to find test.com after clear")
	}
}

func TestRadixEngine_RouteBypassPrecedence(t *testing.T) {
	t.Parallel()
	engine := NewRadixEngine(nil)

	// Bypass added BEFORE unlock must still win on the exact domain.
	engine.Add("gosuslugi.ru", RouteBypass)
	engine.Add("gosuslugi.ru", RouteDefault)
	if id, found := engine.Match("www.gosuslugi.ru"); !found || id != RouteBypass {
		t.Fatalf("expected RouteBypass (0) to win over RouteDefault, got id=%d found=%v", id, found)
	}

	// Bypass added AFTER unlock must also override to RouteBypass.
	engine.Add("sberbank.ru", RouteDefault)
	engine.Add("sberbank.ru", RouteBypass)
	if id, found := engine.Match("online.sberbank.ru"); !found || id != RouteBypass {
		t.Fatalf("expected RouteBypass (0) after override, got id=%d found=%v", id, found)
	}
}

func TestRadixEngine_PriorityAndSubdomainConflictResolution(t *testing.T) {
	t.Parallel()
	eng := NewRadixEngine(nil).(*radixEngine)

	// 1. Ancestor normal bypass protects subdomains against normal unlock lists.
	eng.AddWithPriority("sberbank.ru", RouteBypass, "amnis-ru-bypass", PriorityNormal)
	eng.AddWithPriority("online.sberbank.ru", RouteDefault, "community-unlock", PriorityNormal)
	if id, src, ok := eng.MatchWithSource("online.sberbank.ru"); !ok || id != RouteBypass || src != "amnis-ru-bypass" {
		t.Fatalf("ancestor normal bypass must protect subdomain: got id=%d src=%q ok=%v", id, src, ok)
	}

	// 2. Custom bypass on root overrides normal unlock on a deeper subdomain.
	eng.AddWithPriority("idx.google.com", RouteDefault, "amnis-ai-dev", PriorityNormal)
	eng.AddWithPriority("google.com", RouteBypass, "Custom Direct Bypass", PriorityCustom)
	if id, src, ok := eng.MatchWithSource("idx.google.com"); !ok || id != RouteBypass || src != "Custom Direct Bypass" {
		t.Fatalf("custom bypass root must override normal unlock subdomain: got id=%d src=%q ok=%v", id, src, ok)
	}

	// 3. Explicit custom unlock subdomain still overrides custom bypass parent.
	eng.AddWithPriority("special.google.com", RouteDefault, "Custom Local Domains", PriorityCustom)
	if id, src, ok := eng.MatchWithSource("special.google.com"); !ok || id != RouteDefault || src != "Custom Local Domains" {
		t.Fatalf("narrower custom unlock must override broader custom bypass: got id=%d src=%q ok=%v", id, src, ok)
	}

	// 4. Custom unlock on exact domain overrides normal bypass.
	eng.AddWithPriority("gosuslugi.ru", RouteBypass, "amnis-ru-bypass", PriorityNormal)
	eng.AddWithPriority("gosuslugi.ru", RouteDefault, "Custom Local Domains", PriorityCustom)
	if id, src, ok := eng.MatchWithSource("gosuslugi.ru"); !ok || id != RouteDefault || src != "Custom Local Domains" {
		t.Fatalf("custom unlock must override normal bypass: got id=%d src=%q ok=%v", id, src, ok)
	}
}

func BenchmarkRadixEngine_Match(b *testing.B) {
	engine := NewRadixEngine(nil)
	for i := range 1000 {
		engine.Add(fmt.Sprintf("domain-%d.com", i), 1)
	}
	engine.Add("target.com", 1)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		engine.Match("sub.target.com")
	}
}
