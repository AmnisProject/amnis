package keeneticvpn

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/rci"
)

// ApplySystemRelay switches or restores a Keenetic-managed Wireguard* peer endpoint via HTTP RCI.
// When enabling relay, the current peer endpoint is captured into next.OrigEndpoint (if empty)
// so disabling/clearing relay cleanly restores the original server address.
func ApplySystemRelay(
	ctx context.Context,
	client rci.KeeneticClient,
	rciID string,
	prev, next *config.RelayConfig,
) (updatedNext *config.RelayConfig, changed bool, err error) {
	if client == nil {
		return next, false, errors.New("vpn: RCI client unavailable for system relay")
	}
	rciID = strings.TrimSpace(rciID)
	if !strings.HasPrefix(rciID, "Wireguard") {
		return next, false, nil
	}

	ifaces, err := client.GetInterfaceSnapshot(ctx)
	if err != nil {
		return next, false, fmt.Errorf("vpn: query system interface %s: %w", rciID, err)
	}
	var pubKey, curEndpoint string
	for i := range ifaces {
		if !strings.EqualFold(ifaces[i].ID, rciID) || ifaces[i].Wireguard == nil || len(ifaces[i].Wireguard.Peer) == 0 {
			continue
		}
		p := ifaces[i].Wireguard.Peer[0]
		pubKey = strings.TrimSpace(p.PublicKey)
		if p.RemoteAddress != "" && p.RemotePort > 0 {
			curEndpoint = fmt.Sprintf("%s:%d", p.RemoteAddress, p.RemotePort)
		}
		break
	}
	if pubKey == "" {
		return next, false, fmt.Errorf("vpn: no peer public key found on %s", rciID)
	}

	orig := ""
	if prev != nil && prev.OrigEndpoint != "" {
		orig = prev.OrigEndpoint
	}
	if next != nil && next.OrigEndpoint != "" {
		orig = next.OrigEndpoint
	}

	// Enable or update Cascade Relay on the system peer.
	if next != nil && next.Enabled && next.Endpoint() != "" {
		target := next.Endpoint()
		if orig == "" && curEndpoint != "" && curEndpoint != target {
			orig = curEndpoint
		}
		cp := *next
		cp.OrigEndpoint = orig
		if curEndpoint == target {
			return &cp, false, nil
		}
		cmd := fmt.Sprintf("interface %s wireguard peer %s endpoint %s", rciID, pubKey, target)
		if _, err := client.ExecuteRaw(ctx, cmd); err != nil {
			return &cp, false, fmt.Errorf("vpn: set relay endpoint on %s: %w", rciID, err)
		}
		_ = client.Save(ctx)
		return &cp, true, nil
	}

	// Disable / clear Cascade Relay -> restore original endpoint if recorded.
	if orig != "" && curEndpoint != orig {
		cmd := fmt.Sprintf("interface %s wireguard peer %s endpoint %s", rciID, pubKey, orig)
		if _, err := client.ExecuteRaw(ctx, cmd); err != nil {
			return next, false, fmt.Errorf("vpn: restore original endpoint on %s: %w", rciID, err)
		}
		_ = client.Save(ctx)
		if next != nil {
			cp := *next
			cp.OrigEndpoint = orig
			return &cp, true, nil
		}
		return nil, true, nil
	}
	return next, false, nil
}
