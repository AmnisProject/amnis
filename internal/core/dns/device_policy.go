package dns

import (
	"context"
	"log/slog"
	"net"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"golang.org/x/net/dns/dnsmessage"
)

// DevicePolicyResolver resolves a LAN client IP to its configured per-device routing mode.
type DevicePolicyResolver interface {
	ResolveClientIP(ip string) (mode, name string, routeID uint32, ok bool)
}

// SetDeviceResolver attaches a per-device IP->MAC policy cache to the DNS bridge.
func (b *AmnisDNSBridge) SetDeviceResolver(r DevicePolicyResolver) {
	b.mu.Lock()
	b.devResolver = r
	b.mu.Unlock()
}

// resolveClientDecision determines the query status label and whether resolved A records
// should be injected into the route's kernel IPSet. Direct-only and full-VPN clients skip
// shared IPSet injection so they neither pollute amnis_unlock nor waste Netlink calls.
func (b *AmnisDNSBridge) resolveClientDecision(clientIP string, info queryInspection) (status string, inject bool, devName string) {
	b.mu.RLock()
	resolver := b.devResolver
	b.mu.RUnlock()

	if resolver != nil && clientIP != "" {
		if mode, name, _, ok := resolver.ResolveClientIP(clientIP); ok {
			devName = name
			switch mode {
			case config.DeviceModeDirect:
				return "DIRECT_DEV", false, devName
			case config.DeviceModeFullVPN:
				return "FULL_VPN", false, devName
			}
		}
	}

	if info.isBypass {
		return "BYPASS", false, devName
	}
	if info.isMatch {
		return "HIT", true, devName
	}
	return "PASS", false, devName
}

// processResponse extracts A records from a DNS reply and synchronously injects them
// into the route-specific kernel IPSet with a tight timeout before the reply reaches the client.
func (b *AmnisDNSBridge) processResponse(data []byte, domain string, routeID ulm.RouteID) []string {
	if b.ipset == nil {
		return nil
	}

	var parser dnsmessage.Parser
	if _, err := parser.Start(data); err != nil {
		return nil
	}
	for {
		if _, err := parser.Question(); err != nil {
			break
		}
	}

	var ips []string
	for {
		answer, err := parser.Answer()
		if err != nil {
			break
		}
		if answer.Header.Type == dnsmessage.TypeA {
			if a, ok := answer.Body.(*dnsmessage.AResource); ok {
				ips = append(ips, net.IP(a.A[:]).String())
			}
		}
	}

	if len(ips) == 0 {
		return nil
	}

	targetSet := b.ipsetName
	if routeID > ulm.RouteDefault {
		targetSet = config.ResolveRoutePolicy(uint32(routeID)).IPSetName
	}

	b.l.Debug("intercepted resolved IPs",
		slog.String("domain", domain),
		slog.String(logger.KeySet, targetSet),
		slog.Int(logger.KeyBytes, len(ips)))

	ctxBase := b.ctx
	if ctxBase == nil {
		ctxBase = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctxBase, ipsetInjectTimeout)
	defer cancel()

	if err := b.ipset.AddBatch(ctx, targetSet, ips); err != nil {
		b.l.Error("ipset injection failed",
			slog.String(logger.KeyOp, logger.OpIPSetCreate),
			slog.Any(logger.KeyError, err))
	}
	return ips
}
