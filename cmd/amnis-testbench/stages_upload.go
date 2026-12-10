// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"fmt"
	"path"
	"strings"
)

const uploadStageName = "upload"

type uploadStage struct{}

func (uploadStage) Name() string { return uploadStageName }

func (uploadStage) Run(ctx context.Context, cfg *Config) Result {
	if cfg == nil {
		return Result{Name: uploadStageName, OK: false, Message: msgNilConfig}
	}
	if cfg.Artefacts.LocalBinary == "" && (cfg.Artefacts.BinaryURL == "" || cfg.Artefacts.ChecksumURL == "") {
		return Result{Name: uploadStageName, OK: false, Message: "missing artefact URLs or local_binary"}
	}

	prefix := cfg.prefix()
	remoteBin := prefix + "/bin/amnis"
	remoteTmp := remoteBin + ".tb.tmp"

	if cfg.Artefacts.LocalBinary != "" {
		if err := scpFile(ctx, cfg, cfg.Artefacts.LocalBinary, remoteTmp); err != nil {
			return Result{Name: uploadStageName, OK: false, Message: err.Error()}
		}
		mvCmd := fmt.Sprintf("chmod 755 %s && mv -f %s %s", shellQuote(remoteTmp), shellQuote(remoteTmp), shellQuote(remoteBin))
		if out, err := sshExec(ctx, cfg, mvCmd); err != nil {
			return Result{Name: uploadStageName, OK: false, Message: fmt.Sprintf("install local binary failed: %v (%s)", err, out)}
		}
	} else {
		if err := downloadAndVerifyRemote(ctx, cfg, remoteBin); err != nil {
			return Result{Name: uploadStageName, OK: false, Message: err.Error()}
		}
	}

	if cfg.Artefacts.Preset != "" {
		remotePreset := prefix + "/etc/amnis/preset.json"
		if err := scpFile(ctx, cfg, cfg.Artefacts.Preset, remotePreset); err != nil {
			return Result{Name: uploadStageName, OK: false, Message: err.Error()}
		}
	}
	return Result{Name: uploadStageName, OK: true, Message: "uploaded=" + remoteBin}
}

func downloadAndVerifyRemote(ctx context.Context, cfg *Config, remoteBin string) error {
	assetName := path.Base(cfg.Artefacts.BinaryURL)
	isTar := strings.HasSuffix(assetName, ".tar.gz") || strings.HasSuffix(assetName, ".tgz")
	tmpDir := "/opt/tmp/amnis-tb-upload"

	var script strings.Builder
	fmt.Fprintf(&script, "set -eu; rm -rf %s && mkdir -p %s; ", shellQuote(tmpDir), shellQuote(tmpDir))
	fmt.Fprintf(&script, "curl -fsSL %s -o %s; ", shellQuote(cfg.Artefacts.BinaryURL), shellQuote(tmpDir+"/"+assetName))
	fmt.Fprintf(&script, "curl -fsSL %s -o %s; ", shellQuote(cfg.Artefacts.ChecksumURL), shellQuote(tmpDir+"/checksums.txt"))
	fmt.Fprintf(&script, "cd %s && grep -F %s checksums.txt | sha256sum -c -; ", shellQuote(tmpDir), shellQuote(assetName))
	if isTar {
		fmt.Fprintf(&script, "tar -xzf %s -C %s && mv -f %s/amnis %s && chmod 755 %s; ",
			shellQuote(assetName), shellQuote(tmpDir), shellQuote(tmpDir), shellQuote(remoteBin), shellQuote(remoteBin))
	} else {
		fmt.Fprintf(&script, "chmod 755 %s && mv -f %s %s; ",
			shellQuote(assetName), shellQuote(assetName), shellQuote(remoteBin))
	}
	fmt.Fprintf(&script, "rm -rf %s", shellQuote(tmpDir))

	if out, err := sshExec(ctx, cfg, script.String()); err != nil {
		return fmt.Errorf("download/verify failed: %w (%s)", err, out)
	}
	return nil
}
