package main

import (
	"context"
	"io"

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/config"
)

func runDoctor(ctx context.Context, cfg *config.AmnisConfig, args []string, out io.Writer) error {
	return cli.RunDoctor(ctx, cfg, resolvePIDFile(), args, out)
}
