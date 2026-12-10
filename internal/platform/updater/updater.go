// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// DefaultReleaseRepo is the canonical upstream release repository.
// Private testbench builds may override it via -ldflags.
var DefaultReleaseRepo = "https://github.com/AmnisProject/amnis"

const (
	defaultGitHubAPIBase = "https://api.github.com"
	defaultCheckCacheTTL = 10 * time.Minute
)

// Config configures an OTA update Service.
type Config struct {
	CurrentVersion  string
	RepoURL         string
	GitHubAPIBase   string
	ArchivePrefix   string
	ChecksumName    string
	TargetAmnisBin  string
	TargetAmnisLink string
	TargetAWGBin    string
	HTTPClient      *http.Client
	VerifyNewBinary func(ctx context.Context, binPath string) error
	RestartService  func(ctx context.Context) error
	CacheTTL        time.Duration
	Log             *logger.Logger
}

// CheckResult describes the latest release status relative to the running binary.
type CheckResult struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Available  bool   `json:"available"`
	ReleaseURL string `json:"release_url,omitempty"`
	CheckedAt  string `json:"checked_at"`
	Error      string `json:"error,omitempty"`
}

// StageResult holds the verified installed binaries before service restart.
type StageResult struct {
	TargetVersion string
	ArchiveURL    string
	InstalledAWG  bool
	Backup        *Backup
}

// Service coordinates cached version checks and mutex-guarded fail-closed OTA upgrades.
type Service struct {
	mu       sync.Mutex
	cfg      Config
	applying bool
	cached   *CheckResult
	cachedAt time.Time
}

// NewService constructs a Service with safe Entware defaults.
func NewService(cfg *Config) *Service {
	var c Config
	if cfg != nil {
		c = *cfg
	}
	if strings.TrimSpace(c.RepoURL) == "" {
		c.RepoURL = DefaultReleaseRepo
	}
	if strings.TrimSpace(c.GitHubAPIBase) == "" {
		c.GitHubAPIBase = defaultGitHubAPIBase
	}
	paths := platform.DefaultPaths()
	if c.TargetAmnisBin == "" {
		c.TargetAmnisBin = paths.AmnisBin
	}
	if c.TargetAmnisLink == "" {
		c.TargetAmnisLink = paths.AmnisLink
	}
	if c.TargetAWGBin == "" {
		c.TargetAWGBin = paths.AWGBin
	}
	if c.HTTPClient == nil {
		c.HTTPClient = newDefaultHTTPClient()
	}
	if c.VerifyNewBinary == nil {
		c.VerifyNewBinary = DefaultVerifyNewBinary
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = defaultCheckCacheTTL
	}
	if c.Log == nil {
		c.Log = logger.NewDiscard()
	}
	return &Service{cfg: c}
}

// Check queries the configured release repository for a newer version, using an in-memory TTL cache unless force is true.
func (s *Service) Check(ctx context.Context, force bool) CheckResult {
	s.mu.Lock()
	if !force && s.cached != nil && s.cached.Error == "" && time.Since(s.cachedAt) < s.cfg.CacheTTL {
		cp := *s.cached
		s.mu.Unlock()
		return cp
	}
	repoURL := s.cfg.RepoURL
	ghBase := s.cfg.GitHubAPIBase
	curVer := s.cfg.CurrentVersion
	client := s.cfg.HTTPClient
	s.mu.Unlock()

	res := CheckResult{
		Current:   curVer,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
	apiURL, isGH, err := DeriveReleaseAPIURL(repoURL, ghBase)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	latest, err := FetchLatestReleaseTag(ctx, client, apiURL, isGH)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if !strings.HasPrefix(latest, "v") {
		latest = "v" + latest
	}
	res.Latest = latest
	res.Available = IsUpdateAvailable(curVer, latest)
	res.ReleaseURL = strings.TrimRight(repoURL, "/") + "/releases/tag/" + latest

	s.mu.Lock()
	cp := res
	s.cached = &cp
	s.cachedAt = time.Now()
	s.mu.Unlock()
	return res
}

// TryBeginApply acquires the exclusive OTA apply lock.
func (s *Service) TryBeginApply() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applying {
		return false
	}
	s.applying = true
	return true
}

// EndApply releases the exclusive OTA apply lock.
func (s *Service) EndApply() {
	s.mu.Lock()
	s.applying = false
	s.mu.Unlock()
}

// StageAndVerify downloads, SHA-256 verifies, installs, and smoke-checks targetVer.
// On any failure, previous binaries are rolled back before returning an error.
func (s *Service) StageAndVerify(ctx context.Context, targetVer, repoOverride string) (*StageResult, error) {
	repoURL := strings.TrimSpace(repoOverride)
	if repoURL == "" {
		repoURL = s.cfg.RepoURL
	}
	ver := strings.TrimSpace(targetVer)
	if ver == "" {
		chk := s.Check(ctx, true)
		if chk.Error != "" {
			return nil, fmt.Errorf("update: failed to query latest release: %s", chk.Error)
		}
		ver = chk.Latest
	}
	if !strings.HasPrefix(ver, "v") {
		ver = "v" + ver
	}
	if err := ValidateReleaseVersion(ver); err != nil {
		return nil, err
	}

	archTarget, checksumSuffix, err := ResolveArch(runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	repoBase := strings.TrimRight(repoURL, "/")
	tarName, sumFile := ReleaseAssetNames(s.cfg.ArchivePrefix, s.cfg.ChecksumName, ver, archTarget, checksumSuffix)
	tarURL := fmt.Sprintf("%s/releases/download/%s/%s", repoBase, ver, tarName)
	sumURL := fmt.Sprintf("%s/releases/download/%s/%s", repoBase, ver, sumFile)

	tmpDir, err := os.MkdirTemp("", "amnis-ota-*")
	if err != nil {
		return nil, fmt.Errorf("update: tempdir failed: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tarPath := filepath.Join(tmpDir, "release.tar.gz")
	if dlErr := DownloadFile(ctx, s.cfg.HTTPClient, tarURL, tarPath); dlErr != nil {
		return nil, fmt.Errorf("update: download archive failed: %w", dlErr)
	}
	sumPath := filepath.Join(tmpDir, "checksums.txt")
	if sumErr := DownloadFile(ctx, s.cfg.HTTPClient, sumURL, sumPath); sumErr != nil {
		return nil, fmt.Errorf("update: failed to fetch checksums (%s): %w", sumURL, sumErr)
	}
	if sumErr := VerifyFileSHA256(tarPath, tarName, sumPath); sumErr != nil {
		return nil, sumErr
	}

	backup, installedAWG, err := ExtractAndInstallTarball(tarPath, s.cfg.TargetAmnisBin, s.cfg.TargetAmnisLink, s.cfg.TargetAWGBin)
	if err != nil {
		return nil, err
	}
	if verifyErr := s.cfg.VerifyNewBinary(ctx, s.cfg.TargetAmnisBin); verifyErr != nil {
		backup.Rollback()
		return nil, fmt.Errorf("update: new binary smoke-check failed (rolled back): %w", verifyErr)
	}
	return &StageResult{
		TargetVersion: ver,
		ArchiveURL:    tarURL,
		InstalledAWG:  installedAWG,
		Backup:        backup,
	}, nil
}

// RestartWithRollback restarts the Amnis service and rolls back binaries if restart fails.
func (s *Service) RestartWithRollback(ctx context.Context, backup *Backup) error {
	if s.cfg.RestartService == nil {
		backup.Commit()
		return nil
	}
	if err := s.cfg.RestartService(ctx); err != nil {
		backup.Rollback()
		_ = s.cfg.RestartService(ctx)
		return fmt.Errorf("update: service restart failed (rolled back to previous version): %w", err)
	}
	backup.Commit()
	return nil
}
