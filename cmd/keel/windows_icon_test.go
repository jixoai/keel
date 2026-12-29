package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image/png"
	"sort"
	"testing"
)

// The outer Go executable is what a user launches and what `keel install`
// copies to %LOCALAPPDATA%\Keel\keel.exe. Its icon must come from the linked
// resource object, not from the NSH window client's own Keel.exe. This test
// reads the committed .syso and walks its resource tree so a missing or
// malformed icon fails `go test ./cmd/keel` on any host OS.
func TestWindowsIconResourceObject(t *testing.T) {
	const path = "rsrc_windows_amd64.syso"
	f, err := pe.Open(path)
	if err != nil {
		t.Fatalf("%s: %v (run `go run ./scripts/gen-win-icon`)", path, err)
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatalf("COFF machine = %#x, want amd64", f.Machine)
	}
	if len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
		t.Fatalf("sections = %v, want one .rsrc", f.Sections)
	}
	raw, err := f.Sections[0].Data()
	if err != nil {
		t.Fatal(err)
	}

	resources, err := parseIconResourceSection(raw, 0)
	if err != nil {
		t.Fatalf("parse .rsrc: %v", err)
	}
	icons := map[uint32][]byte{}
	var groups [][]byte
	for _, r := range resources {
		switch r.typ {
		case 3:
			icons[r.name] = r.data
		case 14:
			groups = append(groups, r.data)
		}
	}
	if len(groups) != 1 {
		t.Fatalf("RT_GROUP_ICON entries = %d, want 1", len(groups))
	}
	if len(icons) != 7 {
		t.Fatalf("RT_ICON entries = %d, want 7", len(icons))
	}

	count := int(binary.LittleEndian.Uint16(groups[0][4:]))
	if count != len(icons) {
		t.Fatalf("group lists %d icons, resource has %d", count, len(icons))
	}
	sizes := map[int]bool{}
	for i := 0; i < count; i++ {
		off := 6 + i*14
		if off+14 > len(groups[0]) {
			t.Fatalf("group icon truncated at entry %d", i)
		}
		id := binary.LittleEndian.Uint16(groups[0][off+12:])
		declared := int(binary.LittleEndian.Uint32(groups[0][off+8:]))
		payload, ok := icons[uint32(id)]
		if !ok {
			t.Fatalf("group references RT_ICON %d, missing", id)
		}
		if declared != len(payload) {
			t.Fatalf("RT_ICON %d: group says %d bytes, payload is %d", id, declared, len(payload))
		}
		want := int(groups[0][off])
		if want == 0 {
			want = 256
		}
		w, h, kind, err := iconDimensions(payload)
		if err != nil {
			t.Fatalf("RT_ICON %d: %v", id, err)
		}
		if w != want || h != want {
			t.Fatalf("RT_ICON %d: %dx%d %s, group says %dx%d", id, w, h, kind, want, want)
		}
		sizes[w] = true
	}
	for _, want := range []int{16, 32, 48, 256} {
		if !sizes[want] {
			t.Errorf("icon resource has no %dpx image; sizes = %v", want, sizes)
		}
	}
}

// The icon must be the macOS-style squircle, not a full-bleed Windows square
// (issue #702). File-level proof: every RT_ICON payload keeps alpha, so each
// size has transparent corners (alpha 0) and an opaque center (alpha 255):
// 16/24/32/48/64 are 32-bit DIBs, 128/256 are PNGs. A regenerated syso from a
// full-bleed square source fails here in `go test ./cmd/keel`.
func TestWindowsIconAlpha(t *testing.T) {
	const path = "rsrc_windows_amd64.syso"
	f, err := pe.Open(path)
	if err != nil {
		t.Fatalf("%s: %v (run `go run ./scripts/gen-win-icon`)", path, err)
	}
	defer f.Close()
	raw, err := f.Sections[0].Data()
	if err != nil {
		t.Fatal(err)
	}
	resources, err := parseIconResourceSection(raw, 0)
	if err != nil {
		t.Fatalf("parse .rsrc: %v", err)
	}
	icons := map[uint32][]byte{}
	for _, r := range resources {
		if r.typ == 3 {
			icons[r.name] = r.data
		}
	}
	if len(icons) != 7 {
		t.Fatalf("RT_ICON entries = %d, want 7", len(icons))
	}
	sawDIB := map[int]bool{}
	sawPNG := map[int]bool{}
	for id, payload := range icons {
		w, h, kind, err := iconDimensions(payload)
		if err != nil {
			t.Fatalf("RT_ICON %d: %v", id, err)
		}
		alpha := map[[2]int]uint8{}
		switch kind {
		case "dib":
			// 32-bit BGRA bottom-up rows plus a 1-bit AND mask; row y of the
			// image lives at byte 40 + (h-1-row)*w*4, alpha is the 4th byte.
			if len(payload) < 40+w*h*4 {
				t.Fatalf("RT_ICON %d: DIB payload %d bytes too short for %dx%d", id, len(payload), w, h)
			}
			at := func(x, y int) uint8 {
				return payload[40+((h-y-1)*w+x)*4+3]
			}
			alpha[[2]int{0, 0}] = at(0, 0)
			alpha[[2]int{w - 1, 0}] = at(w-1, 0)
			alpha[[2]int{0, h - 1}] = at(0, h-1)
			alpha[[2]int{w - 1, h - 1}] = at(w-1, h-1)
			alpha[[2]int{w / 2, h / 2}] = at(w/2, h/2)
			sawDIB[w] = true
		case "png":
			img, err := png.Decode(bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("RT_ICON %d: decode PNG: %v", id, err)
			}
			if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
				t.Fatalf("RT_ICON %d: PNG decodes to %v, header says %dx%d", id, img.Bounds(), w, h)
			}
			at := func(x, y int) uint8 {
				_, _, _, a := img.At(x, y).RGBA()
				return uint8(a >> 8)
			}
			alpha[[2]int{0, 0}] = at(0, 0)
			alpha[[2]int{w - 1, 0}] = at(w-1, 0)
			alpha[[2]int{0, h - 1}] = at(0, h-1)
			alpha[[2]int{w - 1, h - 1}] = at(w-1, h-1)
			alpha[[2]int{w / 2, h / 2}] = at(w/2, h/2)
			sawPNG[w] = true
		default:
			t.Fatalf("RT_ICON %d: unexpected payload kind %q", id, kind)
		}
		for _, corner := range [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}} {
			if got := alpha[corner]; got != 0 {
				t.Errorf("RT_ICON %d (%dx%d %s): corner %v alpha = %d, want 0 (macOS-style squircle, not full-bleed)", id, w, h, kind, corner, got)
			}
		}
		if got := alpha[[2]int{w / 2, h / 2}]; got != 255 {
			t.Errorf("RT_ICON %d (%dx%d %s): center alpha = %d, want 255", id, w, h, kind, got)
		}
	}
	for _, want := range []int{16, 24, 32, 48, 64} {
		if !sawDIB[want] {
			t.Errorf("no %dpx DIB payload (have DIB sizes %v, PNG sizes %v)", want, keys(sawDIB), keys(sawPNG))
		}
	}
	for _, want := range []int{128, 256} {
		if !sawPNG[want] {
			t.Errorf("no %dpx PNG payload (have DIB sizes %v, PNG sizes %v)", want, keys(sawDIB), keys(sawPNG))
		}
	}
}

func keys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

type iconResource struct {
	typ, name, lang uint32
	data            []byte
}

// parseIconResourceSection walks IMAGE_RESOURCE_DIRECTORY. dataBase is the
// section RVA for a linked PE; a COFF object stores data offsets relative to
// the section, so the test passes 0.
func parseIconResourceSection(raw []byte, dataBase uint32) ([]iconResource, error) {
	var out []iconResource
	var walk func(off uint32, path []uint32, depth int) error
	walk = func(off uint32, path []uint32, depth int) error {
		if int(off)+16 > len(raw) {
			return fmt.Errorf("directory %#x outside .rsrc (%d bytes)", off, len(raw))
		}
		named := uint32(binary.LittleEndian.Uint16(raw[off+12:]))
		ids := uint32(binary.LittleEndian.Uint16(raw[off+14:]))
		for i := uint32(0); i < named+ids; i++ {
			entry := off + 16 + i*8
			if int(entry)+8 > len(raw) {
				return fmt.Errorf("entry %#x outside .rsrc", entry)
			}
			name := binary.LittleEndian.Uint32(raw[entry:])
			target := binary.LittleEndian.Uint32(raw[entry+4:])
			if name&0x80000000 != 0 {
				return fmt.Errorf("named resource at entry %#x is unsupported", entry)
			}
			next := append(append([]uint32(nil), path...), name)
			if target&0x80000000 != 0 {
				if err := walk(target&0x7fffffff, next, depth+1); err != nil {
					return err
				}
				continue
			}
			if len(path) != 2 {
				return fmt.Errorf("data entry at depth %d, want 3", len(path))
			}
			if int(target)+16 > len(raw) {
				return fmt.Errorf("data entry %#x outside .rsrc", target)
			}
			rva := binary.LittleEndian.Uint32(raw[target:])
			size := binary.LittleEndian.Uint32(raw[target+4:])
			start := int64(rva) - int64(dataBase)
			if start < 0 || start+int64(size) > int64(len(raw)) {
				return fmt.Errorf("resource %d/%d/%d data %#x+%#x outside .rsrc", next[0], next[1], name, rva, size)
			}
			out = append(out, iconResource{typ: next[0], name: next[1], lang: name, data: raw[start : start+int64(size)]})
		}
		return nil
	}
	if err := walk(0, nil, 0); err != nil {
		return nil, err
	}
	return out, nil
}

func iconDimensions(data []byte) (w, h int, kind string, err error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		if len(data) < 24 {
			return 0, 0, "", fmt.Errorf("truncated PNG")
		}
		return int(binary.BigEndian.Uint32(data[16:])), int(binary.BigEndian.Uint32(data[20:])), "png", nil
	}
	if len(data) < 40 || binary.LittleEndian.Uint32(data[0:]) != 40 {
		return 0, 0, "", fmt.Errorf("not a 40-byte DIB or PNG")
	}
	w = int(int32(binary.LittleEndian.Uint32(data[4:])))
	h = int(int32(binary.LittleEndian.Uint32(data[8:]))) / 2
	return w, h, "dib", nil
}
