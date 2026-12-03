package vpn

import (
	"context"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/core/supervisor"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/testutil/netstacktest"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
	"github.com/AmnisProject/amnis/pkg/parsers"
)

func TestNativeProvisioner_Lifecycle_Industrial(t *testing.T) {
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	stack := netstacktest.NewMockManager()

	p := NewNativeProvisioner("test-vpn", client, stack, l)

	t.Run("Initial Status", func(t *testing.T) {
		if p.Status() != supervisor.StatusInactive {
			t.Errorf("Expected Inactive, got %v", p.Status())
		}
	})

	t.Run("Start and Provision", func(t *testing.T) {
		p.SetConfig(&parsers.TransportConfig{Name: "Warp"})

		err := p.Start(context.Background())
		if err != nil {
			t.Fatalf("Start failed: %v", err)
		}

		// Verify RCI interaction via universal mock
		if client.Calls["EnsureInterface"] != 1 {
			t.Error("Provisioner failed to call EnsureInterface")
		}

		// Verify Netstack interaction
		if len(stack.PBRMock.Applied) != 1 {
			t.Error("Provisioner failed to apply PBR policy")
		}

		if p.Status() != supervisor.StatusRunning {
			t.Errorf("Expected Running, got %v", p.Status())
		}
	})

	t.Run("Graceful Teardown", func(t *testing.T) {
		err := p.Stop(context.Background())
		if err != nil {
			t.Fatalf("Stop failed: %v", err)
		}

		if stack.PBRMock.Cleanups != 1 {
			t.Error("Teardown failed to cleanup PBR rules")
		}

		if p.Status() != supervisor.StatusInactive {
			t.Errorf("Expected Inactive, got %v", p.Status())
		}
	})
}

func TestNativeProvisioner_ResolvesKernelInterfaceName(t *testing.T) {
	l := logger.NewDiscard()
	client := rcitest.NewMockClient()
	client.GetInterfacesFunc = func(ctx context.Context) ([]rci.InterfaceStatus, error) {
		return []rci.InterfaceStatus{
			{ID: "Amnis_Warp", Type: TypeWireguard, Index: 2},
		}, nil
	}
	stack := netstacktest.NewMockManager()

	p := NewNativeProvisioner("test-vpn", client, stack, l)
	p.SetConfig(&parsers.TransportConfig{Name: "Warp"})

	if err := p.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	if len(stack.PBRMock.Applied) != 1 {
		t.Fatalf("expected 1 PBR apply call, got %d", len(stack.PBRMock.Applied))
	}
	if stack.PBRMock.Applied[0].Interface != "nwg2" {
		t.Errorf("expected resolved kernel interface nwg2, got %s", stack.PBRMock.Applied[0].Interface)
	}
}

func TestUserspaceProvisioner_ConfigureTunnelDataPlane(t *testing.T) {
	l := logger.NewDiscard()
	stack := netstacktest.NewMockManager()
	uv := NewUserspaceProvisioner("uapi-1", stack, l)

	cfg := &parsers.TransportConfig{
		Name:    "awg31",
		Address: []string{"10.8.1.2/32"},
		MTU:     1324,
	}

	if err := uv.configureTunnelDataPlane(context.Background(), cfg); err != nil {
		t.Fatalf("configureTunnelDataPlane failed: %v", err)
	}

	if got := stack.NetMock.ConfiguredIface["awg0"]; got != "10.8.1.2/32@1324" {
		t.Errorf("expected ConfiguredIface[awg0]=10.8.1.2/32@1324, got %s", got)
	}

	foundMasq := false
	for _, r := range stack.FirewallMock.AppliedRules {
		if r == "masq:awg0" {
			foundMasq = true
			break
		}
	}
	if !foundMasq {
		t.Errorf("expected masq:awg0 in FirewallMock.AppliedRules, got %v", stack.FirewallMock.AppliedRules)
	}

	if len(stack.PBRMock.Applied) != 1 || stack.PBRMock.Applied[0].Interface != "awg0" {
		t.Errorf("expected PBR applied to awg0, got %+v", stack.PBRMock.Applied)
	}
}

func TestBuildUAPIConfig_RangeFormatting(t *testing.T) {
	cfg := &parsers.TransportConfig{
		Auth: map[string]string{
			"PrivateKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"PublicKey":  "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=",
		},
		Obfs: map[string]interface{}{
			"Jc":                     "5",
			"H1":                     []string{"1081077383", "1505901623"},
			"I1":                     "<b 0xc700000001>",
			"HeaderProtectionKey":    "CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC=",
			"ContentPaddingAddition": []string{"0", "48"},
			"RandomTrailers":         "on",
			"DisableCookies":         "on",
		},
		Endpoint: "198.51.100.1:51820",
	}

	uapi, err := BuildUAPIConfig(cfg)
	if err != nil {
		t.Fatalf("BuildUAPIConfig failed: %v", err)
	}
	for _, want := range []string{
		"h1=1081077383-1505901623\n",
		"i1=<b 0xc700000001>\n",
		"header_protection_key=0820820820820820820820820820820820820820820820820820820820820820\n",
		"content_padding_addition=0-48\n",
		"random_trailers=true\n",
		"disable_cookies=true\n",
	} {
		if !strings.Contains(uapi, want) {
			t.Errorf("expected %q in UAPI output, got:\n%s", want, uapi)
		}
	}
}
