// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/pkg/parsers"
)

func startMockUAPIServer(t *testing.T, response string) (sockPath string, received <-chan string) {
	t.Helper()
	sockPath = filepath.Join(t.TempDir(), "awg0.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	ch := make(chan string, 4)
	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				var b strings.Builder
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					line := sc.Text()
					b.WriteString(line + "\n")
					if line == "" {
						break
					}
				}
				ch <- b.String()
				_, _ = c.Write([]byte(response))
			}(conn)
		}
	}()
	return sockPath, ch
}

func TestSendAndProbeUAPI_SuccessAndErrnoFailure(t *testing.T) {
	t.Parallel()
	sockOK, recv := startMockUAPIServer(t, "errno=0\n\n")

	if err := sendUAPI(context.Background(), sockOK, "set=1\nprivate_key=abc\n\n"); err != nil {
		t.Fatalf("sendUAPI expected success, got %v", err)
	}
	got := <-recv
	if !strings.Contains(got, "set=1") {
		t.Errorf("unexpected UAPI request: %q", got)
	}

	if err := probeUAPI(context.Background(), sockOK); err != nil {
		t.Fatalf("probeUAPI expected success, got %v", err)
	}
	gotProbe := <-recv
	if !strings.Contains(gotProbe, "get=1") {
		t.Errorf("unexpected UAPI probe request: %q", gotProbe)
	}

	sockErr, _ := startMockUAPIServer(t, "errno=22\n\n")
	if err := sendUAPI(context.Background(), sockErr, "set=1\n\n"); err == nil {
		t.Fatal("expected error when UAPI daemon returns errno=22")
	}
}

func TestBuildUAPIConfig_ValidationAndKeepalive(t *testing.T) {
	t.Parallel()
	baseCfg := func() *parsers.TransportConfig {
		return &parsers.TransportConfig{
			Auth: map[string]string{
				"PrivateKey": "dGVzdC1wcml2YXRlLWtleS1hd2czMS0wMDAwMDAwMDA=",
				"PublicKey":  "dGVzdC1wdWJsaWMta2V5LWF3ZzMxLTAwMDAwMDAwMDA=",
			},
			Obfs: map[string]any{
				"HeaderProtectionKey": "dGVzdC1ocGsta2V5LWF3ZzMxLW1vZGVhLTAwMDAwMDA=",
			},
			Endpoint:            "198.51.100.10:51820",
			PersistentKeepalive: 15,
		}
	}

	out, err := BuildUAPIConfig(baseCfg())
	if err != nil {
		t.Fatalf("BuildUAPIConfig valid failed: %v", err)
	}
	if !strings.Contains(out, "persistent_keepalive_interval=15\n") {
		t.Errorf("expected custom keepalive 15, got:\n%s", out)
	}

	rangeCfg := baseCfg()
	rangeCfg.PersistentKeepalive = 25
	rangeCfg.PersistentKeepaliveMax = 35
	outRange, err := BuildUAPIConfig(rangeCfg)
	if err != nil {
		t.Fatalf("BuildUAPIConfig range keepalive failed: %v", err)
	}
	if !strings.Contains(outRange, "persistent_keepalive_interval=25-35\n") {
		t.Errorf("expected range keepalive 25-35, got:\n%s", outRange)
	}

	badPSK := baseCfg()
	badPSK.Auth["PresharedKey"] = "not-base64!"
	if _, err := BuildUAPIConfig(badPSK); err == nil {
		t.Error("expected error for invalid PresharedKey")
	}

	badHPK := baseCfg()
	badHPK.Obfs["HeaderProtectionKey"] = "short-key"
	if _, err := BuildUAPIConfig(badHPK); err == nil {
		t.Error("expected error for invalid HeaderProtectionKey")
	}
}
