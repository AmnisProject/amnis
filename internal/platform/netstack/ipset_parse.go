// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"errors"
	"fmt"
	"net"
	"syscall"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
)

func parseIPSetEntry(raw string) (*netlink.IPSetEntry, error) {
	var (
		ip   net.IP
		cidr uint8
	)
	if parsedIP, ipNet, err := net.ParseCIDR(raw); err == nil {
		ip = parsedIP
		ones, _ := ipNet.Mask.Size()
		if ones <= 0 || ones > 32 {
			return nil, fmt.Errorf("refusing invalid CIDR prefix in ipset: %s", raw)
		}
		cidr = uint8(ones)
	} else {
		ip = net.ParseIP(raw)
		if ip == nil {
			return nil, fmt.Errorf("invalid IP or CIDR: %q", raw)
		}
	}

	ipv4 := ip.To4()
	if ipv4 == nil {
		return nil, fmt.Errorf("IPv6 not supported in Kernel 4.9 ipset: %q", raw)
	}

	entry := &netlink.IPSetEntry{
		IP:      ipv4,
		Replace: true,
	}
	if cidr > 0 && cidr < 32 {
		entry.CIDR = cidr
	}
	return entry, nil
}

func formatIPSetEntries(entries []netlink.IPSetEntry) []string {
	out := make([]string, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		if e.IP == nil {
			continue
		}
		if e.CIDR > 0 && e.CIDR < 32 {
			out = append(out, fmt.Sprintf("%s/%d", e.IP.String(), e.CIDR))
		} else {
			out = append(out, e.IP.String())
		}
	}
	return out
}

func isIPSetExistsErr(err error) bool {
	return errors.Is(err, syscall.EEXIST) || errors.Is(err, nl.IPSetError(nl.IPSET_ERR_EXIST))
}
