// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testConfig() *Config {
	cfg := &Config{
		sshExec: func(_ context.Context, _ *Config, _ string) (string, error) {
			return "ok", nil
		},
		scpFile: func(_ context.Context, _ *Config, _, _ string) error {
			return nil
		},
		scpGetFile: func(_ context.Context, _ *Config, _, _ string) error {
			return nil
		},
	}
	cfg.Target.Host = "192.168.1.1"
	cfg.Target.User = "root"
	cfg.Target.Key = "~/.ssh/id_ed25519"
	cfg.Target.SingleTarget = true
	cfg.Target.EntwarePrefix = "/opt"
	cfg.Artefacts.BinaryURL = "https://example.invalid/amnis_0.49.1_linux_mipsle_softfloat.tar.gz"
	cfg.Artefacts.ChecksumURL = "https://example.invalid/checksums-mipsle.txt"
	cfg.Artefacts.Preset = "testdata/preset-basic.json"
	cfg.Scenarios = []string{"preflight", "upload"}
	cfg.Output.BundleDir = "runs"
	return cfg
}

func TestShellQuote(t *testing.T) {
	t.Parallel()
	if got := shellQuote("foo'bar;rm -rf /"); got != `'foo'\''bar;rm -rf /'` {
		t.Fatalf("unexpected shellQuote result: %q", got)
	}
}

func TestAllStages_Success(t *testing.T) {
	t.Parallel()
	for _, st := range defaultStages() {
		t.Run(st.Name(), func(t *testing.T) {
			t.Parallel()
			res := st.Run(context.Background(), testConfig())
			if !res.OK || res.Name != st.Name() {
				t.Fatalf("stage %s failed: %+v", st.Name(), res)
			}
		})
	}
}

func TestUploadStage_UnpacksTarballAndVerifiesSHA256(t *testing.T) {
	t.Parallel()
	var captured string
	cfg := testConfig()
	cfg.sshExec = func(_ context.Context, _ *Config, cmd string) (string, error) {
		captured = cmd
		return "ok", nil
	}
	res := uploadStage{}.Run(context.Background(), cfg)
	if !res.OK {
		t.Fatalf("uploadStage failed: %+v", res)
	}
	for _, want := range []string{"sha256sum -c -", "tar -xzf", "checksums.txt"} {
		if !strings.Contains(captured, want) {
			t.Errorf("expected %q in upload command: %s", want, captured)
		}
	}
}

func TestRunner_HonorsScenariosAndReporterWritesStages(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.Scenarios = []string{"preflight", "probe"}
	cfg.Budget.TotalDuration = "30s"
	outDir := t.TempDir()

	results := (Runner{cfg: cfg}).Run(context.Background())
	if len(results) != 2 || results[0].Name != "preflight" || results[1].Name != "probe" {
		t.Fatalf("unexpected filtered stage results: %+v", results)
	}

	if err := (Reporter{}).Write(results, outDir); err != nil {
		t.Fatalf("Reporter.Write failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "result.json"))
	if err != nil {
		t.Fatalf("read result.json: %v", err)
	}
	var payload ReportPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal result.json: %v", err)
	}
	if payload.Verdict != "green" || len(payload.Stages) != 2 {
		t.Fatalf("unexpected report payload: %+v", payload)
	}
}

func TestLoadConfig_ExpandsEnvAndDecryptsSOPS(t *testing.T) {
	t.Setenv("AMNIS_TESTBENCH_HOST", "198.51.100.1")
	dir := t.TempDir()

	plainPath := filepath.Join(dir, "plain.yaml")
	plainYAML := "target:\n  host: \"${AMNIS_TESTBENCH_HOST}\"\n  user: \"root\"\n  key: \"~/.ssh/id_ed25519\"\nscenarios:\n  - preflight\n"
	if err := os.WriteFile(plainPath, []byte(plainYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(plainPath)
	if err != nil || cfg.Target.Host != "198.51.100.1" {
		t.Fatalf("loadConfig plain failed: cfg=%+v err=%v", cfg, err)
	}

	sopsPath := filepath.Join(dir, "testbench.sops.yaml")
	if writeErr := os.WriteFile(sopsPath, []byte("target:\n  host: ENC[AES256_GCM,data:abc]\nsops:\n  version: 3.9.4\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	origDecrypt := sopsDecryptFile
	t.Cleanup(func() { sopsDecryptFile = origDecrypt })
	sopsDecryptFile = func(p string) ([]byte, error) {
		if p != sopsPath {
			t.Fatalf("unexpected path: %s", p)
		}
		return []byte(plainYAML), nil
	}

	sopsCfg, err := loadConfig(sopsPath)
	if err != nil || sopsCfg.Target.Host != "198.51.100.1" {
		t.Fatalf("loadConfig sops failed: cfg=%+v err=%v", sopsCfg, err)
	}
}
