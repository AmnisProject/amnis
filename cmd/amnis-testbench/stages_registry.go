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
