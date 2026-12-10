// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/platform/rci/flex"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestNewRCITunnelProbe(t *testing.T) {
	t.Parallel()
	if NewRCITunnelProbe(nil) != nil {
		t.Fatal("expected nil probe for nil client")
	}

	handshakeAt := int(time.Now().Add(-30 * time.Second).Unix())
	mock := &rcitest.MockClient{
		Calls: make(map[string]int),
		GetInterfaceSnapshotFunc: func(_ context.Context) ([]rci.InterfaceStatus, error) {
			return []rci.InterfaceStatus{
				{
					ID:        "Wireguard0",
					Index:     0,
					Type:      "Wireguard",
					Link:      flex.Bool(true),
					Connected: flex.Bool(true),
					Wireguard: &rci.WGStatus{
						Peer: []rci.WGPeerStatus{{
							RemoteAddress: "203.0.113.10",
							LastHandshake: handshakeAt,
							RXBytes:       1024,
							TXBytes:       2048,
						}},
					},
				},
			}, nil
		},
	}

	probe := NewRCITunnelProbe(mock)
	st, ok := probe(context.Background())
	if !ok || !st.Active || st.Iface != "nwg0" || st.Endpoint != "203.0.113.10" || st.RxBytes != 1024 || st.TxBytes != 2048 {
		t.Fatalf("unexpected probe state: ok=%v state=%+v", ok, st)
	}

	mock.GetInterfaceSnapshotFunc = func(_ context.Context) ([]rci.InterfaceStatus, error) {
		return nil, errors.New("rci down")
	}
	if _, ok := probe(context.Background()); ok {
		t.Fatal("expected ok=false on RCI error")
	}
}
