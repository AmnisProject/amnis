#!/usr/bin/env bash
# Copyright (c) 2026 Amnis Project
# SPDX-License-Identifier: AGPL-3.0-only
#
# Enforces the Amnis file granularity ceiling (<= 250 lines) for all non-test Go files.

set -euo pipefail

MAX_LINES="${MAX_LINES:-250}"
failed=0

while IFS= read -r -d '' file; do
  lines=$(wc -l < "$file")
  if (( lines > MAX_LINES )); then
    printf 'GRANULARITY FAIL: %s has %d lines (max %d)\n' "$file" "$lines" "$MAX_LINES" >&2
    failed=1
  fi
done < <(find cmd internal pkg -type f -name '*.go' ! -name '*_test.go' -print0 2>/dev/null)

if (( failed != 0 )); then
  exit 1
fi

printf 'Granularity check passed (all non-test Go files <= %d lines).\n' "$MAX_LINES"
