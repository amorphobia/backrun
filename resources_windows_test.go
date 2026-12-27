package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

func TestApplicationIcon(t *testing.T) {
	if _, err := os.Stat("backrun_windows_amd64.syso"); os.IsNotExist(err) {
		t.Skip("run go generate . to test the linked Windows resources")
	}
	resource := func(kind, id windows.ResourceID) []byte {
		t.Helper()
		info, err := windows.FindResource(0, id, kind)
		if err != nil {
			t.Fatalf("resource type %d, ID %d: %v", kind, id, err)
		}
		data, err := windows.LoadResourceData(0, info)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	data, err := os.ReadFile("assets/backrun.svg")
	if err != nil {
		t.Fatal(err)
	}
	icon, err := ui.ParseSVG(data)
	if err != nil {
		t.Fatal(err)
	}

	// MyGo requests group 1. In the linked group, each entry ends in a
	// two-byte RT_ICON resource ID instead of the ICO's four-byte offset.
	group := resource(windows.RT_GROUP_ICON, 1)
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	if len(group) != 6+14*len(sizes) || !bytes.Equal(group[:6], []byte{0, 0, 1, 0, byte(len(sizes)), 0}) {
		t.Fatal("unexpected Windows icon group")
	}
	for i, size := range sizes {
		entry := group[6+14*i:]
		if entry[0] != byte(size) || entry[1] != byte(size) || binary.LittleEndian.Uint16(entry[6:]) != 32 {
			t.Fatalf("expected a 32-bit %d px icon, got %x", size, entry[:14])
		}
		id := windows.ResourceID(binary.LittleEndian.Uint16(entry[12:]))
		got := resource(windows.RT_ICON, id)
		var want bytes.Buffer
		if err := png.Encode(&want, icon.Image(size, size, nil)); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want.Bytes()) {
			t.Errorf("%d px icon differs from assets/backrun.svg; rerun go generate .", size)
		}
	}
}
