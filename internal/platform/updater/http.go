// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package updater

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/network"
)

// DefaultHTTPClient returns the hardened OTA HTTP client with TLS 1.2+, SSRF-safe dialing,
// proxy disabled, and HTTPS-downgrade + GitHub host redirect protection.
func DefaultHTTPClient() *http.Client {
	return newDefaultHTTPClient()
}

func newDefaultHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	policy := &network.TrustPolicy{}
	return &http.Client{
		Timeout: 95 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         policy.SafeDialContext(dialer),
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: checkOTARedirect,
	}
}

func checkOTARedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("update: too many redirects")
	}
	if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("update: blocked HTTPS-to-%s redirect", req.URL.Scheme)
	}
	if len(via) > 0 && isGitHubOrigin(via[0].URL.Hostname()) && !isAllowedGitHubRedirectHost(req.URL.Hostname()) {
		return fmt.Errorf("update: blocked redirect from GitHub to untrusted host %q", req.URL.Hostname())
	}
	return nil
}

func isGitHubOrigin(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "github.com" || h == "api.github.com"
}

func isAllowedGitHubRedirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "github.com" || h == "api.github.com" ||
		h == "githubusercontent.com" || strings.HasSuffix(h, ".githubusercontent.com")
}

// DeriveReleaseAPIURL computes the GitHub or Gitea latest-release API endpoint for repoURL.
func DeriveReleaseAPIURL(repoURL, githubAPIBase string) (apiURL string, isGitHub bool, err error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(repoURL), "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", false, fmt.Errorf("invalid repo URL %q", repoURL)
	}
	path := strings.Trim(u.Path, "/")
	if !strings.Contains(path, "/") {
		return "", false, fmt.Errorf("repo URL must contain owner/repo path: %q", repoURL)
	}
	if strings.EqualFold(u.Hostname(), "github.com") {
		if githubAPIBase == "" {
			githubAPIBase = defaultGitHubAPIBase
		}
		return fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(githubAPIBase, "/"), path), true, nil
	}
	return fmt.Sprintf("%s://%s/api/v1/repos/%s/releases?limit=1", u.Scheme, u.Host, path), false, nil
}

type releaseDTO struct {
	TagName string `json:"tag_name"`
}

// FetchLatestReleaseTag fetches the newest release tag from GitHub or Gitea API.
func FetchLatestReleaseTag(ctx context.Context, client *http.Client, apiURL string, isGitHub bool) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, http.NoBody)
	if err != nil {
		return "", err
	}
	if isGitHub {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "amnis-updater")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected HTTP %d", resp.StatusCode)
	}
	body := io.LimitReader(resp.Body, 1024*1024)
	if isGitHub {
		var single releaseDTO
		if derr := json.NewDecoder(body).Decode(&single); derr != nil || single.TagName == "" {
			return "", errors.New("no releases found in GitHub repository")
		}
		return single.TagName, nil
	}
	var list []releaseDTO
	if derr := json.NewDecoder(body).Decode(&list); derr != nil || len(list) == 0 || list[0].TagName == "" {
		return "", errors.New("no releases found in repository")
	}
	return list[0].TagName, nil
}

// DownloadFile downloads rawURL to dst with a 32 MiB cap.
func DownloadFile(ctx context.Context, client *http.Client, rawURL, dst string) error {
	reqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d for %s", resp.StatusCode, rawURL)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, MaxDownloadBytes+1))
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(dst)
		return err
	}
	if n > MaxDownloadBytes {
		_ = os.Remove(dst)
		return errors.New("update: download exceeds 32 MB limit")
	}
	return closeErr
}
