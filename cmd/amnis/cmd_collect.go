// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func runCollect(ctx context.Context, l *logger.Logger, args ...string) error {
	return cli.RunCollect(ctx, l, args...)
}
