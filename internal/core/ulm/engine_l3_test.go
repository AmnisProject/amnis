package ulm

import (
	"testing"
)

func TestL3Engine_Storage_Industrial(t *testing.T) {
	engine := NewL3Engine()

	t.Run("Add and Count CIDR", func(t *testing.T) {
		_ = engine.Add("10.0.0.0/8", 1)
		_ = engine.Add("192.168.1.0/24", 2)

		if engine.Count() != 2 {
			t.Errorf("expected 2 entries, got %d", engine.Count())
		}

		entries := engine.Entries()
		if len(entries) != 2 {
			t.Errorf("expected 2 entries in list, got %d", len(entries))
		}
	})

	t.Run("Invalid CIDR Handling", func(t *testing.T) {
		err := engine.Add("invalid-ip", 1)
		if err == nil {
			t.Error("expected error for invalid CIDR, got nil")
		}
	})

	t.Run("Clear Engine", func(t *testing.T) {
		engine.Clear()
		if engine.Count() != 0 {
			t.Error("expected 0 entries after Clear()")
		}
	})
}
