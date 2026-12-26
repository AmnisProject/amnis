#!/usr/bin/env bash
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
#
# Hermetic static binary smoke test for Keenetic (cmd/amnis) and OpenWrt (cmd/amnis-wrt).

set -euo pipefail

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

build_and_smoke() {
  local name="$1"
  local pkg="$2"
  local bin="${TMP_DIR}/${name}"

  CGO_ENABLED=0 go build -trimpath -tags=netgo,osusergo -ldflags="-s -w" -o "$bin" "$pkg"

  if command -v file >/dev/null 2>&1; then
    local info
    info="$(file "$bin")"
    if ! printf '%s' "$info" | grep -qiE 'statically linked|static-pie linked'; then
      printf 'SMOKE FAIL: %s is not statically linked: %s\n' "$name" "$info" >&2
      exit 1
    fi
  fi

  "$bin" version >/dev/null
  "$bin" --help >/dev/null
  printf 'Smoke PASS: %s (%s)\n' "$name" "$("$bin" version | head -n 1)"
}

build_and_smoke "amnis" "./cmd/amnis"
build_and_smoke "amnis-wrt" "./cmd/amnis-wrt"
