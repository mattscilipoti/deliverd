package elmble

import "testing"

// The GATT table of the Veepeak OBDCheck BLE+ as printed by obdx on 2026-11-12.
func TestPickPairUsesTheSerialServiceNotTheVendorOne(t *testing.T) {
	uuids := [][]string{
		{"00002a05-0000-1000-8000-00805f9b34fb"},
		{"00002a00-0000-1000-8000-00805f9b34fb", "00002a01-0000-1000-8000-00805f9b34fb"},
		{"0000fff2-0000-1000-8000-00805f9b34fb", "0000fff1-0000-1000-8000-00805f9b34fb", "00002902-0000-1000-8000-00805f9b34fb"},
		{"00002a29-0000-1000-8000-00805f9b34fb"},
		{"0000ffd1-0000-1000-8000-00805f9b34fb", "0000fff1-0000-1000-8000-00805f9b34fb", "0000ffe1-0000-1000-8000-00805f9b34fb", "0000fff3-0000-1000-8000-00805f9b34fb"},
		{"00006387-3c17-d293-8e48-14fe2e4da212"},
	}
	svc, n, w, ok := PickPair(uuids)
	if !ok || svc != 2 || n != 1 || w != 0 {
		t.Fatalf("picked service %d notify %d write %d ok %v; want service 2 (fff0), notify index 1, write index 0", svc, n, w, ok)
	}
	if _, _, _, ok := PickPair(uuids[:2]); ok {
		t.Error("no pair should be found without the serial service")
	}
}
