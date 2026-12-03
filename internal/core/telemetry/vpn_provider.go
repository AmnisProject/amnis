package telemetry

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/rci"
)

const (
	defaultVPNRefreshTTL = 3 * time.Second
	defaultVPNTimeout    = 2 * time.Second
)

// VPNProvider publishes active tunnel telemetry into NetworkSnapshot.
type VPNProvider struct {
	client     rci.KeeneticClient
	localProbe func() (vpnState, bool)
	ttl        time.Duration
	timeout    time.Duration

	mu         sync.RWMutex
	state      vpnState
	lastUpdate time.Time
}

type vpnState struct {
	handshakeAge time.Duration
	rxBytes      uint64
	txBytes      uint64
	active       bool
	protocol     string
	endpoint     string
	iface        string
}

// NewVPNProvider returns a provider backed by RCI with local userspace awg fallback.
func NewVPNProvider(client rci.KeeneticClient) *VPNProvider {
	return &VPNProvider{
		client:     client,
		localProbe: detectUserspaceAWGTunnel,
		ttl:        defaultVPNRefreshTTL,
		timeout:    defaultVPNTimeout,
	}
}

// ID returns the telemetry identifier for this provider.
func (p *VPNProvider) ID() string { return "vpn" }

// Provide fills NetworkSnapshot VPN fields from cache, refreshing when stale.
func (p *VPNProvider) Provide(ctx context.Context, s *Snapshot) {
	p.mu.RLock()
	stale := time.Since(p.lastUpdate) >= p.ttl
	state := p.state
	p.mu.RUnlock()

	if stale {
		if fresh, ok := p.refresh(ctx); ok {
			state = fresh
		}
	}

	s.Network.VPNActive = state.active
	s.Network.VPNProtocol = state.protocol
	s.Network.VPNEndpoint = state.endpoint
	s.Network.VPNIface = state.iface
	s.Network.VPNHandshakeAge = state.handshakeAge
	s.Network.VPNRxBytes = state.rxBytes
	s.Network.VPNTxBytes = state.txBytes
}

func (p *VPNProvider) refresh(parent context.Context) (vpnState, bool) {
	if parent == nil {
		parent = context.Background()
	}

	var state vpnState
	rciOK := false
	if p.client != nil {
		ctx, cancel := context.WithTimeout(parent, p.timeout)
		ifaces, err := p.client.GetInterfaceSnapshot(ctx)
		cancel()
		if err == nil {
			rciOK = true
			state = pickActiveTunnel(ifaces)
		}
	}

	// Always probe local userspace awg* interface if no native RCI tunnel is active,
	// including when RCI client is nil or temporarily unavailable.
	if !state.active && p.localProbe != nil {
		if localState, ok := p.localProbe(); ok {
			state = localState
			rciOK = true
		}
	}

	if !rciOK {
		return vpnState{}, false
	}

	p.mu.Lock()
	p.state = state
	p.lastUpdate = time.Now()
	p.mu.Unlock()

	return state, true
}

func detectUserspaceAWGTunnel() (vpnState, bool) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return vpnState{}, false
	}
	for i := range ifaces {
		name := ifaces[i].Name
		if strings.HasPrefix(name, "awg") && (ifaces[i].Flags&net.FlagUp) != 0 {
			rx, tx := readSysNetCounters(name)
			ep, hsAge := probeUserspaceUAPI(name)
			if ep == "" {
				ep = name
			}
			return vpnState{
				active:       true,
				protocol:     "AmneziaWG",
				endpoint:     ep,
				iface:        name,
				handshakeAge: hsAge,
				rxBytes:      rx,
				txBytes:      tx,
			}, true
		}
	}
	return vpnState{}, false
}

func probeUserspaceUAPI(iface string) (endpoint string, hsAge time.Duration) {
	sockPath := fmt.Sprintf("/var/run/amneziawg/%s.sock", iface)
	conn, err := net.DialTimeout("unix", sockPath, 300*time.Millisecond)
	if err != nil {
		return "", 0
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	if _, err := io.WriteString(conn, "get=1\n\n"); err != nil {
		return "", 0
	}
	var lastHS int64
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			break
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "endpoint":
			endpoint = v
		case "last_handshake_time_sec":
			if parsed, pErr := strconv.ParseInt(v, 10, 64); pErr == nil && parsed > lastHS {
				lastHS = parsed
			}
		}
	}
	if lastHS > 0 {
		hsAge = handshakeAge(int(lastHS))
	}
	return endpoint, hsAge
}

func readSysNetCounters(iface string) (rx, tx uint64) {
	rx = readUint64File(fmt.Sprintf("/sys/class/net/%s/statistics/rx_bytes", iface))
	tx = readUint64File(fmt.Sprintf("/sys/class/net/%s/statistics/tx_bytes", iface))
	return rx, tx
}

func readUint64File(path string) uint64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func pickActiveTunnel(ifaces []rci.InterfaceStatus) vpnState {
	for i := range ifaces {
		iface := &ifaces[i]
		if iface.Type != "Wireguard" {
			continue
		}
		if !iface.Link.Value() || !iface.Connected.Value() {
			continue
		}
		if iface.Wireguard == nil || len(iface.Wireguard.Peer) == 0 {
			continue
		}
		peer := &iface.Wireguard.Peer[0]
		var rx, tx uint64
		if peer.RXBytes > 0 {
			rx = uint64(peer.RXBytes)
		}
		if peer.TXBytes > 0 {
			tx = uint64(peer.TXBytes)
		}
		return vpnState{
			active:       true,
			protocol:     "AmneziaWG",
			endpoint:     peer.RemoteAddress,
			iface:        fmt.Sprintf("nwg%d", iface.Index),
			handshakeAge: handshakeAge(peer.LastHandshake),
			rxBytes:      rx,
			txBytes:      tx,
		}
	}
	return vpnState{}
}

// handshakeAge normalizes KeeneticOS RCI relative seconds (e.g. 79) and Unix timestamps (> 1e9).
func handshakeAge(raw int) time.Duration {
	if raw <= 0 {
		return 0
	}
	// Values >= 1_000_000_000 (Sep 2001+) are Unix epoch timestamps; smaller positive values are relative age seconds.
	if raw >= 1_000_000_000 {
		d := time.Since(time.Unix(int64(raw), 0))
		if d < 0 {
			return 0
		}
		return d
	}
	return time.Duration(raw) * time.Second
}
