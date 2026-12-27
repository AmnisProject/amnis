// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/setup"
	"github.com/AmnisProject/amnis/internal/core/vpn"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

func resolveApplyTarget(ctx context.Context, raw string, store *vpn.Store, client rci.KeeneticClient) (profile, iface string, err error) {
	if resolved, storeErr := cli.ResolveStoredProfile(store, raw); storeErr == nil {
		return resolved, "", nil
	} else if sysIface := setup.InferSystemTunnelIface(raw); sysIface != "" {
		if client != nil {
			ifaces, rciErr := client.GetInterfaces(ctx)
			if rciErr == nil {
				for i := range ifaces {
					if strings.EqualFold(ifaces[i].ID, raw) || fmt.Sprintf("nwg%d", ifaces[i].Index) == sysIface {
						return strings.TrimSpace(raw), sysIface, nil
					}
				}
				return "", "", fmt.Errorf("vpn apply: system interface %q not found on router (%w)", raw, storeErr)
			}
		}
		return strings.TrimSpace(raw), sysIface, nil
	} else {
		return "", "", fmt.Errorf("vpn apply: %w", storeErr)
	}
}

func extractBackendFlag(args []string) (backend string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--backend" || args[i] == "-backend" {
			if i+1 >= len(args) {
				return "", nil, errors.New("flag --backend requires auto|native|userspace")
			}
			i++
			backend = strings.TrimSpace(args[i])
			continue
		}
		if val, ok := strings.CutPrefix(args[i], "--backend="); ok {
			backend = strings.TrimSpace(val)
			continue
		}
		rest = append(rest, args[i])
	}
	return backend, rest, nil
}

func parseVPNAddArgs(args []string) (id, source string, err error) {
	fs := flag.NewFlagSet("vpn add", flag.ContinueOnError)
	fs.StringVar(&id, "id", "", "Custom ID for the profile")

	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if (args[i] == "--id" || args[i] == "-id") && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		if source == "" {
			source = args[i]
		}
	}
	if err := fs.Parse(flagArgs); err != nil {
		return "", "", err
	}
	if source == "" {
		return "", "", errors.New("usage: amnis vpn add <source> [--id name]")
	}
	return id, source, nil
}

func filepathBase(path string) string {
	parts := strings.Split(strings.ReplaceAll(path, "\\", "/"), "/")
	base := parts[len(parts)-1]
	return strings.TrimSuffix(base, filepath.Ext(base))
}
