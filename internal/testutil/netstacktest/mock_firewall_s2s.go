package netstacktest

import (
	"context"

	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

func (m *MockFirewall) ApplySubnetRules(_ context.Context, rules []netstack.SubnetRule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ApplyErr != nil {
		return m.ApplyErr
	}
	m.SubnetRules = append([]netstack.SubnetRule(nil), rules...)
	return nil
}
