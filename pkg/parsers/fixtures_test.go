// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package parsers

import (
	"embed"
	"testing"
)

//go:embed testdata/*
var testData embed.FS

// getTestFile returns the content of a file from testdata or fails the test
func getTestFile(t *testing.T, name string) string {
	t.Helper()
	content, err := testData.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("Failed to read test file %s: %v", name, err)
	}
	return string(content)
}
