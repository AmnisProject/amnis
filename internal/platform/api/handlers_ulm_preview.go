package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/atomicfs"
)

const maxPreviewBytes = 2 * 1024 * 1024

func validateExternalListURL(raw string) (string, error) {
	resolved := ulm.NormalizeListURL(raw)
	u, err := url.Parse(resolved)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return "", errors.New("invalid URL (expected https:// or http://)")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return "", errors.New("local hostnames are not allowed for external lists")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return "", errors.New("private or loopback IP addresses are not allowed")
		}
	}
	return resolved, nil
}

func (s *Server) handleULMListPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string `json:"url"`
		Content string `json:"content"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var (
		reader      io.Reader
		resolvedURL string
	)
	if strings.TrimSpace(req.URL) != "" {
		var err error
		resolvedURL, err = validateExternalListURL(req.URL)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, resolvedURL, http.NoBody)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		httpReq.Header.Set("User-Agent", "Amnis-ULM/1.0")
		client := &http.Client{Timeout: 10 * time.Second}
		resp, err := client.Do(httpReq)
		if err != nil {
			writeError(w, http.StatusBadGateway, "fetch failed: "+err.Error())
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode))
			return
		}
		reader = io.LimitReader(resp.Body, maxPreviewBytes)
	} else {
		reader = strings.NewReader(req.Content)
	}

	var domains, cidrs int
	sample := make([]string, 0, 12)
	err := ulm.NewNormalizer().Normalize(r.Context(), reader, func(val string, ctype ulm.ContentType) {
		if ctype == ulm.TypeCIDR {
			cidrs++
		} else {
			domains++
		}
		if len(sample) < 12 {
			sample = append(sample, val)
		}
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "parse failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resolved_url": resolvedURL,
		"domains":      domains,
		"cidrs":        cidrs,
		"total":        domains + cidrs,
		"sample":       sample,
	})
}

func normalizeCustomEntry(raw string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(raw))
	if d == "" {
		return "", false
	}
	if strings.ContainsAny(d, " \t\r\n/\\;|&$`") {
		if ip, _, err := net.ParseCIDR(d); err == nil && ip.To4() != nil {
			return d, true
		}
		return "", false
	}
	if ip := net.ParseIP(d); ip != nil && ip.To4() != nil {
		return d, true
	}
	if !strings.Contains(d, ".") || strings.HasPrefix(d, ".") || strings.HasSuffix(d, ".") {
		return "", false
	}
	return d, true
}

func readCustomLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{}
	}
	out := make([]string, 0)
	for _, line := range strings.Split(string(data), "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t)
		}
	}
	return out
}

func appendCustomLine(path, entry string) error {
	lines := readCustomLines(path)
	for _, l := range lines {
		if strings.EqualFold(l, entry) {
			return nil
		}
	}
	lines = append(lines, entry)
	return atomicfs.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func removeCustomLine(path, entry string) error {
	target := strings.ToLower(strings.TrimSpace(entry))
	lines := readCustomLines(path)
	kept := make([]string, 0, len(lines))
	for _, l := range lines {
		if !strings.EqualFold(l, target) {
			kept = append(kept, l)
		}
	}
	content := ""
	if len(kept) > 0 {
		content = strings.Join(kept, "\n") + "\n"
	}
	return atomicfs.WriteFile(path, []byte(content), 0o644)
}

func sanitizeListSlug(raw string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case (r == '-' || r == '_' || r == ' ' || r == '.') && b.Len() > 0 && !prevDash:
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 36 {
			break
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		res = fmt.Sprintf("list-%d", time.Now().Unix()%100000)
	}
	return res
}

func normalizeListTags(tags []string, category string) []string {
	seen := make(map[string]struct{}, len(tags)+1)
	out := make([]string, 0, len(tags)+1)
	add := func(raw string) {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || len(v) > 24 {
			return
		}
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	add(category)
	for _, t := range tags {
		add(t)
		if len(out) >= 4 {
			break
		}
	}
	return out
}
