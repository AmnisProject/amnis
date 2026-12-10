// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

func defaultStages() []Stage {
	return []Stage{
		preflightStage{},
		uploadStage{},
		installStage{},
		probeStage{},
		startStage{},
		collectStage{},
		teardownStage{},
	}
}
