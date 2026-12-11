package elm

import (
	"reflect"
	"testing"
)

func TestAssembleSingleFrame(t *testing.T) {
	got := Assemble("7E8 03 41 0C 1A\n")
	if want := []int{0x41, 0x0C, 0x1A}; !reflect.DeepEqual(got["7E8"], want) {
		t.Fatalf("got %v want %v", got["7E8"], want)
	}
}

func TestAssembleDropsTruncatedSingleFrame(t *testing.T) {
	// Declares 6 bytes, carries 3.
	if got := Assemble("7E8 06 43 00 00\n"); len(got["7E8"]) != 0 {
		t.Fatalf("partial payload returned: %v", got)
	}
}

func TestAssembleMultiFrame(t *testing.T) {
	got := Assemble("7E8 10 0A 49 02 01 31 32 33\n7E8 21 34 35 36 00 00 00 00\n")
	want := []int{0x49, 0x02, 0x01, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x00}[:10]
	if !reflect.DeepEqual(got["7E8"], want) {
		t.Fatalf("got %v want %v", got["7E8"], want)
	}
}

func TestAssembleDropsShortMultiFrame(t *testing.T) {
	// First frame declares 10 bytes; the consecutive frame never arrives.
	if got := Assemble("7E8 10 0A 49 02 01 31 32 33\n"); len(got["7E8"]) != 0 {
		t.Fatalf("short reply returned: %v", got)
	}
}

func TestAssembleKeepsGoodIDBesideBadID(t *testing.T) {
	got := Assemble("7E8 03 41 0C 1A\n7E9 06 43 00 00\n")
	if len(got["7E8"]) != 3 || len(got["7E9"]) != 0 {
		t.Fatalf("got %v", got)
	}
}
