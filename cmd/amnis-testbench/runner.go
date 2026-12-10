// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"strings"
	"time"
)

// Runner executes the configured testbench stages under optional time budget.
type Runner struct {
	stages []Stage
	cfg    *Config
}

// Run executes the requested scenarios (or all default stages) sequentially.
func (r Runner) Run(ctx context.Context) []Result {
	stages := r.stages
	if len(stages) == 0 {
		stages = selectStages(r.cfg)
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if r.cfg != nil && strings.TrimSpace(r.cfg.Budget.TotalDuration) != "" {
		if d, err := time.ParseDuration(strings.TrimSpace(r.cfg.Budget.TotalDuration)); err == nil && d > 0 {
			runCtx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
	}

	results := make([]Result, 0, len(stages))
	for _, stage := range stages {
		if runCtx.Err() != nil {
			results = append(results, Result{
				Name:    stage.Name(),
				OK:      false,
				Message: "skipped: " + runCtx.Err().Error(),
			})
			continue
		}
		results = append(results, stage.Run(runCtx, r.cfg))
	}
	return results
}

func selectStages(cfg *Config) []Stage {
	all := defaultStages()
	if cfg == nil || len(cfg.Scenarios) == 0 {
		return all
	}
	byName := make(map[string]Stage, len(all))
	for _, s := range all {
		byName[s.Name()] = s
	}

	selected := make([]Stage, 0, len(cfg.Scenarios))
	for _, name := range cfg.Scenarios {
		n := strings.ToLower(strings.TrimSpace(name))
		if n == "all" {
			return all
		}
		if st, ok := byName[n]; ok {
			selected = append(selected, st)
		}
	}
	if len(selected) == 0 {
		return all
	}
	return selected
}
