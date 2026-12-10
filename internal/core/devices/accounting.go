// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import "context"

// SetAccountant attaches an optional per-device VPN traffic accounting backend (AMNIS_ACCT).
func (t *Tracker) SetAccountant(a TrafficAccountant) {
	t.acct.Store(&a)
}

func (t *Tracker) readAccounting(ctx context.Context) map[string]TrafficStats {
	ptr := t.acct.Load()
	if ptr == nil || *ptr == nil {
		return nil
	}
	stats, err := (*ptr).ReadDeviceAccounting(ctx)
	if err != nil {
		return nil
	}
	return stats
}

func (t *Tracker) syncAccounting(ctx context.Context, list []DeviceInfo) {
	ptr := t.acct.Load()
	if ptr == nil || *ptr == nil {
		return
	}
	ips := make([]string, 0, len(list))
	for i := range list {
		if list[i].Active && list[i].IP != "" {
			ips = append(ips, list[i].IP)
		}
	}
	if len(ips) > 0 {
		_ = (*ptr).SyncDeviceAccounting(ctx, ips)
	}
}
