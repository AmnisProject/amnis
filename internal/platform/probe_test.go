// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// mockFileInfo implements fs.FileInfo for testing.
type mockFileInfo struct {
	name string
}

func (m mockFileInfo) Name() string       { return m.name }
func (m mockFileInfo) Size() int64        { return 0 }
func (m mockFileInfo) Mode() fs.FileMode  { return 0 }
func (m mockFileInfo) ModTime() time.Time { return time.Time{} }
func (m mockFileInfo) IsDir() bool        { return false }
func (m mockFileInfo) Sys() interface{}   { return nil }

// MockFS implements the FS interface for testing.
type MockFS struct {
	ReadFileFunc func(name string) ([]byte, error)
	StatFunc     func(name string) (fs.FileInfo, error)
	ReadDirFunc  func(name string) ([]fs.DirEntry, error)
}

func (m *MockFS) ReadFile(name string) ([]byte, error) {
	if m.ReadFileFunc != nil {
		return m.ReadFileFunc(name)
	}
	return nil, fs.ErrNotExist
}

func (m *MockFS) Stat(name string) (fs.FileInfo, error) {
	if m.StatFunc != nil {
		return m.StatFunc(name)
	}
	return nil, fs.ErrNotExist
}

func (m *MockFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if m.ReadDirFunc != nil {
		return m.ReadDirFunc(name)
	}
	return nil, errors.New("not implemented")
}

func TestGetKernelVersion(t *testing.T) {
	l := logger.Default()
	mock := &MockFS{
		ReadFileFunc: func(name string) ([]byte, error) {
			if name == "/proc/sys/kernel/osrelease" {
				return []byte("4.9.230\n"), nil
			}
			return nil, fs.ErrNotExist
		},
	}

	p := NewCustomProber(mock, l)
	version, err := p.GetKernelVersion()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if version != "4.9.230" {
		t.Errorf("expected 4.9.230, got %s", version)
	}

	// Error case
	mockErr := &MockFS{
		ReadFileFunc: func(name string) ([]byte, error) {
			return nil, errors.New("read error")
		},
	}
	pErr := NewCustomProber(mockErr, l)
	version, err = pErr.GetKernelVersion()
	if err == nil {
		t.Error("expected error, got nil")
	}
	if version != "unknown" {
		t.Errorf("expected unknown version on error, got %s", version)
	}
}

func TestGetPPEStatus(t *testing.T) {
	l := logger.Default()
	tests := []struct {
		name     string
		files    map[string]bool
		wantPPE  bool
		wantType string
	}{
		{
			name:     "Modern PPE",
			files:    map[string]bool{"/proc/ppe": true},
			wantPPE:  true,
			wantType: "PPE",
		},
		{
			name:     "Legacy HWNAT",
			files:    map[string]bool{"/proc/net/hwnat": true},
			wantPPE:  true,
			wantType: "HWNAT",
		},
		{
			name:     "No PPE",
			files:    map[string]bool{},
			wantPPE:  false,
			wantType: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &MockFS{
				StatFunc: func(name string) (fs.FileInfo, error) {
					if tt.files[name] {
						return mockFileInfo{name: name}, nil
					}
					return nil, fs.ErrNotExist
				},
			}
			p := NewCustomProber(mock, l)
			gotPPE, gotType := p.GetPPEStatus()
			if gotPPE != tt.wantPPE || gotType != tt.wantType {
				t.Errorf("GetPPEStatus() = (%v, %v), want (%v, %v)", gotPPE, gotType, tt.wantPPE, tt.wantType)
			}
		})
	}
}

func TestGetWEDStatus(t *testing.T) {
	l := logger.Default()
	mockFound := &MockFS{
		StatFunc: func(name string) (fs.FileInfo, error) {
			if name == "/sys/kernel/debug/ppe0/wed_status" {
				return mockFileInfo{name: name}, nil
			}
			return nil, fs.ErrNotExist
		},
	}
	if !NewCustomProber(mockFound, l).GetWEDStatus() {
		t.Error("expected WED status true")
	}

	mockNotFound := &MockFS{
		StatFunc: func(name string) (fs.FileInfo, error) {
			return nil, fs.ErrNotExist
		},
	}
	if NewCustomProber(mockNotFound, l).GetWEDStatus() {
		t.Error("expected WED status false")
	}
}

func TestGetCPUFeatures(t *testing.T) {
	l := logger.Default()
	cpuInfo := `Processor	: MIPS 1004Kc V2.15
BogoMIPS	: 586.54
Features	: fp dsp dsp2 mt
ase		: mips16 dsp mt
Options		: pfc vint perf
`
	mock := &MockFS{
		ReadFileFunc: func(name string) ([]byte, error) {
			return []byte(cpuInfo), nil
		},
	}
	p := NewCustomProber(mock, l)
	features := p.GetCPUFeatures()

	if !features["fp"] || !features["mips16"] || !features["pfc"] {
		t.Errorf("missing expected features: %v", features)
	}
}
