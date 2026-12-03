package telemetry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func activeWGFixture(lastHandshakeEpoch int) []rci.InterfaceStatus {
	return []rci.InterfaceStatus{
		{ID: "eth0", Type: "Ethernet", Link: flex.Bool(true), Connected: flex.Bool(true)},
		{
			ID:        "Amnis_warp",
			Type:      "Wireguard",
			Link:      flex.Bool(true),
			Connected: flex.Bool(true),
			Wireguard: &rci.WGStatus{
				PublicKey: "pk",
				Peer: []rci.WGPeerStatus{
					{
						PublicKey:     "peer-pk",
						RemoteAddress: "203.0.113.10",
						RemotePort:    51820,
						LastHandshake: lastHandshakeEpoch,
						Online:        flex.Bool(true),
					},
				},
			},
		},
	}
}

func TestVPNProvider_Provide_ActiveTunnel(t *testing.T) {
	t.Parallel()
	handshakeAt := time.Now().Add(-30 * time.Second).Unix()
	mock := &rcitest.MockClient{
		Calls: make(map[string]int),
		GetInterfaceSnapshotFunc: func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return activeWGFixture(int(handshakeAt)), nil
		},
	}

	p := NewVPNProvider(mock)
	p.localProbe = func() (vpnState, bool) { return vpnState{}, false }
	snap := &Snapshot{}
	p.Provide(context.Background(), snap)

	if !snap.Network.VPNActive || snap.Network.VPNProtocol != "AmneziaWG" || snap.Network.VPNEndpoint != "203.0.113.10" {
		t.Fatalf("unexpected network snapshot: %+v", snap.Network)
	}
	if snap.Network.VPNHandshakeAge < 29*time.Second || snap.Network.VPNHandshakeAge > 31*time.Second {
		t.Errorf("VPNHandshakeAge = %s, want ~30s", snap.Network.VPNHandshakeAge)
	}
}

func TestVPNProvider_Provide_NilClientRunsLocalProbe(t *testing.T) {
	t.Parallel()
	p := NewVPNProvider(nil)
	p.localProbe = func() (vpnState, bool) {
		return vpnState{active: true, protocol: "AmneziaWG", endpoint: "awg0"}, true
	}

	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if !snap.Network.VPNActive || snap.Network.VPNEndpoint != "awg0" {
		t.Fatalf("expected userspace awg0 detected even when RCI client is nil, got %+v", snap.Network)
	}
}

func TestVPNProvider_Provide_RCIError_RetainsPrevious(t *testing.T) {
	t.Parallel()
	mock := &rcitest.MockClient{
		Calls: make(map[string]int),
		GetInterfaceSnapshotFunc: func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return activeWGFixture(int(time.Now().Unix())), nil
		},
	}

	p := NewVPNProvider(mock)
	p.localProbe = func() (vpnState, bool) { return vpnState{}, false }
	p.ttl = 1 * time.Millisecond

	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if !snap.Network.VPNActive {
		t.Fatal("initial provide must populate VPNActive")
	}

	mock.GetInterfaceSnapshotFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return nil, errors.New("rci unreachable")
	}
	time.Sleep(3 * time.Millisecond)
	p.Provide(context.Background(), snap)

	if !snap.Network.VPNActive {
		t.Error("expected previous VPNActive=true retained on transient RCI error")
	}
}

func TestHandshakeAge_RelativeSecondsAndUnixEpoch(t *testing.T) {
	t.Parallel()
	if got := handshakeAge(0); got != 0 {
		t.Errorf("handshakeAge(0) = %v, want 0", got)
	}
	if got := handshakeAge(-5); got != 0 {
		t.Errorf("handshakeAge(-5) = %v, want 0", got)
	}
	// KeeneticOS 5.2 RCI reports relative seconds (e.g. 79).
	if got := handshakeAge(79); got != 79*time.Second {
		t.Errorf("handshakeAge(79) = %v, want 79s", got)
	}
	// Unix epoch timestamp.
	ts := int(time.Now().Add(-45 * time.Second).Unix())
	got := handshakeAge(ts)
	if got < 43*time.Second || got > 47*time.Second {
		t.Errorf("handshakeAge(unix -45s) = %v, want ~45s", got)
	}
}
