// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/api"
)

const (
	defaultModelPath   = "/tmp/sysinfo/model"
	defaultReleasePath = "/etc/openwrt_release"
	defaultKmodPath    = "/sys/module/amneziawg"
)

// SystemInfo summarizes detected OpenWrt hardware, OS release, and Data Plane capabilities.
type SystemInfo struct {
	Model          string             `json:"model"`
	OSRelease      string             `json:"os_release"`
	Target         string             `json:"target,omitempty"`
	HasNFT         bool               `json:"has_nft"`
	HasAWGGo       bool               `json:"has_awg_go"`
	HasKmodAWG     bool               `json:"has_kmod_awg"`
	SelectedBridge string             `json:"selected_bridge"`
	Segments       []api.SetupSegment `json:"segments"`
}

// DetectSystemInfo probes OpenWrt release metadata, nft/AWG availability, and LAN bridges.
func DetectSystemInfo() SystemInfo {
	return detectSystemInfoFrom(defaultModelPath, defaultReleasePath, defaultKmodPath, platform.OpenWrtPaths().AWGBin)
}

func detectSystemInfoFrom(modelPath, releasePath, kmodPath, awgBinPath string) SystemInfo {
	info := SystemInfo{
		Model:          readTrimmedFile(modelPath),
		SelectedBridge: DefaultBridge,
	}
	rel := parseOpenWrtRelease(readTrimmedFile(releasePath))
	if desc := rel["DISTRIB_DESCRIPTION"]; desc != "" {
		info.OSRelease = desc
	} else if r := rel["DISTRIB_RELEASE"]; r != "" {
		info.OSRelease = "OpenWrt " + r
	}
	info.Target = rel["DISTRIB_TARGET"]

	if _, err := exec.LookPath("nft"); err == nil {
		info.HasNFT = true
	}
	if _, err := os.Stat(awgBinPath); err == nil {
		info.HasAWGGo = true
	}
	if _, err := os.Stat(kmodPath); err == nil {
		info.HasKmodAWG = true
	}

	info.Segments = discoverLANBridges()
	if len(info.Segments) > 0 {
		info.SelectedBridge = info.Segments[0].Bridge
	}
	return info
}

func parseOpenWrtRelease(raw string) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func discoverLANBridges() []api.SetupSegment {
	ifaces, err := net.Interfaces()
	if err != nil {
		return defaultLANSegments()
	}
	var out []api.SetupSegment
	for i := range ifaces {
		name := ifaces[i].Name
		if !strings.HasPrefix(name, "br-") && !strings.HasPrefix(name, "br0") {
			continue
		}
		addr := firstIPv4Addr(&ifaces[i])
		desc := "OpenWrt Bridge " + name
		if name == DefaultBridge {
			desc = "Main LAN Bridge (br-lan)"
		}
		seg := api.SetupSegment{
			ID:          name,
			Bridge:      name,
			Description: desc,
			Address:     addr,
		}
		if name == DefaultBridge {
			out = append([]api.SetupSegment{seg}, out...)
		} else {
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return defaultLANSegments()
	}
	return out
}

func defaultLANSegments() []api.SetupSegment {
	return []api.SetupSegment{{
		ID:          DefaultBridge,
		Bridge:      DefaultBridge,
		Description: "Main LAN Bridge (br-lan)",
	}}
}

func firstIPv4Addr(iface *net.Interface) string {
	addrs, err := iface.Addrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP.To4() != nil {
			return ipNet.IP.To4().String()
		}
	}
	return ""
}

func readTrimmedFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

func readSysNetCounter(iface, stat string) uint64 {
	b, err := os.ReadFile("/sys/class/net/" + iface + "/statistics/" + stat)
	if err != nil {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}
