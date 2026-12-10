// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package atomicfs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFile_AtomicAndPermissions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "nested", "secret.conf")
	want := []byte("PrivateKey = test\n")

	if err := WriteFile(target, want, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content = %q, want %q", string(got), string(want))
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("perm = %o, want 0600", info.Mode().Perm())
	}

	// Ensure no stray .tmp files left behind.
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected 1 file in dir, got %d", len(entries))
	}
}

func TestWriteFile_OverwritePreservesLatest(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "state.json")
	if err := WriteFile(target, []byte(`{"v":1}`), 0o640); err != nil {
		t.Fatalf("first WriteFile() error = %v", err)
	}
	if err := WriteFile(target, []byte(`{"v":2}`), 0o640); err != nil {
		t.Fatalf("second WriteFile() error = %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(got) != `{"v":2}` {
		t.Errorf("content = %q, want %q", string(got), `{"v":2}`)
	}
}

func TestWriteFile_ErrorWhenParentIsFile(t *testing.T) {
	t.Parallel()

	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("setup blocker: %v", err)
	}
	if err := WriteFile(filepath.Join(blocker, "child"), []byte("y"), 0o600); err == nil {
		t.Fatal("expected error when parent path is a file")
	}
}
