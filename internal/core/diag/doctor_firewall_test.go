// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"strings"
	"testing"
)

func TestValidateKeeneticMangle_BUG10(t *testing.T) {
	t.Parallel()

	healthyMangle := strings.Join([]string{
		"-N AMNIS_MANGLE",
		"-A AMNIS_MANGLE -j AMNIS_S2S",
		"-A AMNIS_MANGLE -d 10.0.0.0/8 -j RETURN",
		"-A AMNIS_MANGLE -j CONNMARK --restore-mark --nfmask 0xff --ctmask 0xff",
		"-A AMNIS_MANGLE -j AMNIS_DEVICES",
		"-A AMNIS_MANGLE -m mark --mark 0x0/0xff -m set --match-set amnis_unlock dst -j MARK --set-xmark 0x64/0xff",
		"-A AMNIS_MANGLE -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff",
	}, "\n")
	healthyPre := "-P PREROUTING ACCEPT\n-A PREROUTING -i br0 -j AMNIS_MANGLE\n"
	healthyS2S := "-N AMNIS_S2S\n-A AMNIS_S2S -d 10.200.20.0/24 -j MARK --set-xmark 0x64/0xff\n"

	if err := ValidateKeeneticMangle(healthyMangle, healthyPre, healthyS2S, "amnis_unlock", true); err != nil {
		t.Fatalf("expected healthy mangle to pass, got: %v", err)
	}

	// Empty AMNIS_MANGLE after NDM flush MUST fail (BUG-10).
	if err := ValidateKeeneticMangle("-N AMNIS_MANGLE\n", healthyPre, "", "amnis_unlock", false); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty AMNIS_MANGLE error, got: %v", err)
	}

	// Missing PREROUTING jump MUST fail.
	if err := ValidateKeeneticMangle(healthyMangle, "-P PREROUTING ACCEPT\n", healthyS2S, "amnis_unlock", true); err == nil || !strings.Contains(err.Error(), "PREROUTING") {
		t.Fatalf("expected PREROUTING jump error, got: %v", err)
	}

	// Empty AMNIS_S2S when site_to_site is configured MUST fail.
	if err := ValidateKeeneticMangle(healthyMangle, healthyPre, "-N AMNIS_S2S\n", "amnis_unlock", true); err == nil || !strings.Contains(err.Error(), "AMNIS_S2S") {
		t.Fatalf("expected empty AMNIS_S2S error, got: %v", err)
	}
}

func TestValidateKeeneticS2SInbound_BUG11(t *testing.T) {
	t.Parallel()

	healthyFwd := "-N AMNIS_FORWARD\n-A AMNIS_FORWARD -o nwg1 -j ACCEPT\n-A AMNIS_FORWARD -j AMNIS_S2S_IN\n"
	healthyIn := "-N AMNIS_S2S_IN\n-A AMNIS_S2S_IN -s 10.200.20.0/24 -i nwg1 -o br0 -j ACCEPT\n"

	if err := ValidateKeeneticS2SInbound(healthyFwd, healthyIn, true); err != nil {
		t.Fatalf("expected healthy S2S inbound to pass, got: %v", err)
	}
	if err := ValidateKeeneticS2SInbound("", "", false); err != nil {
		t.Fatalf("disabled S2S inbound must not fail, got: %v", err)
	}
	if err := ValidateKeeneticS2SInbound("-N AMNIS_FORWARD\n", healthyIn, true); err == nil || !strings.Contains(err.Error(), "AMNIS_S2S_IN") {
		t.Fatalf("expected missing AMNIS_FORWARD jump error, got: %v", err)
	}
	if err := ValidateKeeneticS2SInbound(healthyFwd, "-N AMNIS_S2S_IN\n", true); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty AMNIS_S2S_IN error, got: %v", err)
	}
}
