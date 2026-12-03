package openwrt

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const chainDNSDstNAT = "amnis_dns_dstnat"

var _ platform.DNSInterceptor = (*DNSInterceptor)(nil)

// DNSInterceptor manages LAN :53 -> Amnis DNS micro-proxy redirection via a dedicated
// nftables NAT chain (`amnis_dns_dstnat`) inside `table inet amnis`.
// Removing the chain or deleting `table inet amnis` restores stock dnsmasq in <10ms
// with zero DNS blackhole and zero fw4 reload churn.
type DNSInterceptor struct {
	log   *logger.Logger
	exec  Commander
	table string
}

// NewDNSInterceptor constructs an OpenWrt nftables DNS redirect interceptor.
func NewDNSInterceptor(l *logger.Logger) *DNSInterceptor {
	if l == nil {
		l = logger.NewDiscard()
	}
	return &DNSInterceptor{
		log:   l.WithComponent("openwrt-dns-hook"),
		exec:  realCommander{},
		table: NFTTableName,
	}
}

// InstallHook atomically installs UDP/TCP port 53 redirect rules on the given LAN bridge.
func (d *DNSInterceptor) InstallHook(ctx context.Context, bridge string, listenPort int) error {
	br := strings.TrimSpace(bridge)
	if br == "" {
		br = DefaultBridge
	}
	if !isValidIfaceName(br) {
		return fmt.Errorf("openwrt-dns: invalid bridge interface %q", br)
	}
	if listenPort <= 0 || listenPort > 65535 {
		return fmt.Errorf("openwrt-dns: invalid listen port %d", listenPort)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "add table inet %s\n", d.table)
	fmt.Fprintf(&b, "add chain inet %s %s { type nat hook prerouting priority dstnat - 10; policy accept; }\n", d.table, chainDNSDstNAT)
	fmt.Fprintf(&b, "flush chain inet %s %s\n", d.table, chainDNSDstNAT)
	fmt.Fprintf(&b, "add rule inet %s %s iifname %q udp dport 53 redirect to :%d\n", d.table, chainDNSDstNAT, br, listenPort)
	fmt.Fprintf(&b, "add rule inet %s %s iifname %q tcp dport 53 redirect to :%d\n", d.table, chainDNSDstNAT, br, listenPort)

	if _, err := d.exec.RunStdin(ctx, b.String(), "nft", "-f", "-"); err != nil {
		return fmt.Errorf("openwrt-dns: install hook: %w", err)
	}
	d.log.Info("installed nftables DNS redirect hook",
		slog.String(logger.KeyOp, "dns-hook-install"),
		slog.String(logger.KeyBridge, br),
		slog.Int(logger.KeyPort, listenPort))
	return nil
}

// RemoveHook deletes the DNS redirect chain, immediately restoring direct LAN access to dnsmasq.
func (d *DNSInterceptor) RemoveHook(ctx context.Context) error {
	_, err := d.exec.Run(ctx, "nft", "delete", "chain", "inet", d.table, chainDNSDstNAT)
	if err != nil && !isNFTNotFound(err) {
		return fmt.Errorf("openwrt-dns: remove hook: %w", err)
	}
	d.log.Info("removed nftables DNS redirect hook", slog.String(logger.KeyOp, "dns-hook-remove"))
	return nil
}
