// Command verify-pe-icon inspects the resource section of a built Windows PE
// and proves the application icon is really in the binary, not merely that a
// PNG exists in the repository.
//
// It reads IMAGE_DIRECTORY_ENTRY_RESOURCE, walks the resource directory, and
// cross-checks every RT_GROUP_ICON entry against its RT_ICON payload (bytes,
// dimensions, encoding), including the macOS-style squircle alpha contract:
// every icon size keeps transparent corners (alpha 0) and an opaque center
// (alpha 255). Use it after a release build:
//
//	go run ./scripts/gen-win-icon
//	GOOS=windows GOARCH=amd64 go build -o /tmp/keel.exe ./cmd/keel
//	go run ./scripts/verify-pe-icon /tmp/keel.exe
//
// The release workflow runs it on every windows/amd64 variant. Exit status 1
// means the binary would show a default/no application icon.
package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image/png"
	"os"
	"sort"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
)

type resourceData struct {
	typ, name, lang uint32
	data            []byte
}

type resourceSection struct {
	raw  []byte
	base uint32 // section RVA; data-entry offsets are RVAs in the image
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: verify-pe-icon <windows-exe> [...]")
		os.Exit(2)
	}
	failed := false
	for _, path := range os.Args[1:] {
		if err := verify(path); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

func verify(path string) error {
	f, err := pe.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return fmt.Errorf("not a PE32+ image (the release target is windows/amd64)")
	}
	if oh.Magic != 0x20b {
		return fmt.Errorf("optional header magic %#x is not PE32+", oh.Magic)
	}
	if len(oh.DataDirectory) <= 2 {
		return fmt.Errorf("no resource data directory")
	}
	dir := oh.DataDirectory[2]
	if dir.VirtualAddress == 0 || dir.Size == 0 {
		return fmt.Errorf("resource data directory is empty: the binary has no icon resource")
	}

	var rsrc *pe.Section
	for _, s := range f.Sections {
		start := s.VirtualAddress
		end := start + maxUint32(s.VirtualSize, s.Size)
		if dir.VirtualAddress >= start && dir.VirtualAddress < end {
			rsrc = s
			break
		}
	}
	if rsrc == nil {
		return fmt.Errorf("resource directory RVA %#x is not inside a section", dir.VirtualAddress)
	}
	raw, err := rsrc.Data()
	if err != nil {
		return err
	}

	section := &resourceSection{raw: raw, base: rsrc.VirtualAddress}
	resources, err := section.parse()
	if err != nil {
		return err
	}

	var icons = map[uint32][]byte{}
	var groups []resourceData
	for _, r := range resources {
		switch r.typ {
		case rtIcon:
			icons[r.name] = r.data
		case rtGroupIcon:
			groups = append(groups, r)
		}
	}
	if len(groups) == 0 {
		return fmt.Errorf("resource section has no RT_GROUP_ICON (14): Explorer would show a generic icon")
	}
	if len(icons) == 0 {
		return fmt.Errorf("resource section has no RT_ICON (3)")
	}

	iconIDs := make([]int, 0, len(icons))
	for id := range icons {
		iconIDs = append(iconIDs, int(id))
	}
	sort.Ints(iconIDs)

	fmt.Printf("%s: PE32+ x86-64, %s RVA=0x%x size=0x%x\n",
		path, rsrc.Name, dir.VirtualAddress, dir.Size)
	fmt.Printf("  RT_ICON: %d entries (IDs %v)\n", len(icons), iconIDs)

	sizes := map[int]bool{}
	for _, group := range groups {
		entries, err := groupEntries(group.data)
		if err != nil {
			return fmt.Errorf("RT_GROUP_ICON %d: %w", group.name, err)
		}
		fmt.Printf("  RT_GROUP_ICON: id=%d lang=%d, %d icons\n", group.name, group.lang, len(entries))
		for _, e := range entries {
			payload, ok := icons[uint32(e.id)]
			if !ok {
				return fmt.Errorf("RT_GROUP_ICON references RT_ICON %d, which is missing", e.id)
			}
			if uint32(len(payload)) != e.size {
				return fmt.Errorf("RT_ICON %d is %d bytes, group says %d", e.id, len(payload), e.size)
			}
			w, h, kind, err := imageDimensions(payload)
			if err != nil {
				return fmt.Errorf("RT_ICON %d: %w", e.id, err)
			}
			want := int(e.width)
			if want == 0 {
				want = 256
			}
			if w != want || h != want {
				return fmt.Errorf("RT_ICON %d is %dx%d but the group says %dx%d", e.id, w, h, want, want)
			}
			if err := checkAlpha(payload, w, h, kind); err != nil {
				return fmt.Errorf("RT_ICON %d (%dx%d %s): %w", e.id, w, h, kind, err)
			}
			sizes[w] = true
			fmt.Printf("    RT_ICON %d: %dx%d %s %d bytes (corners alpha 0, center alpha 255)\n", e.id, w, h, kind, len(payload))
		}
	}
	for _, required := range []int{16, 256} {
		if !sizes[required] {
			return fmt.Errorf("icon resource has no %dpx image", required)
		}
	}
	fmt.Printf("  ok: %d sizes present, 16..256\n", len(sizes))
	return nil
}

// checkAlpha asserts the squircle shape survives the PE resource: every payload
// keeps alpha, so the four corners are transparent (alpha 0) and the center is
// opaque (alpha 255). DIBs are 32-bit BGRA bottom-up rows; PNGs are decoded.
func checkAlpha(payload []byte, w, h int, kind string) error {
	alphaAt := func(x, y int) (uint8, error) {
		if kind == "dib" {
			if len(payload) < 40+w*h*4 {
				return 0, fmt.Errorf("DIB payload %d bytes too short for %dx%d", len(payload), w, h)
			}
			return payload[40+((h-y-1)*w+x)*4+3], nil
		}
		img, err := png.Decode(bytes.NewReader(payload))
		if err != nil {
			return 0, fmt.Errorf("decode PNG: %w", err)
		}
		if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
			return 0, fmt.Errorf("PNG decodes to %v, header says %dx%d", img.Bounds(), w, h)
		}
		_, _, _, a := img.At(x, y).RGBA()
		return uint8(a >> 8), nil
	}
	corners := [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}}
	for _, c := range corners {
		a, err := alphaAt(c[0], c[1])
		if err != nil {
			return err
		}
		if a != 0 {
			return fmt.Errorf("corner %v alpha = %d, want 0 (macOS-style squircle, not a full-bleed square)", c, a)
		}
	}
	a, err := alphaAt(w/2, h/2)
	if err != nil {
		return err
	}
	if a != 255 {
		return fmt.Errorf("center alpha = %d, want 255", a)
	}
	return nil
}

func maxUint32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func (s *resourceSection) parse() ([]resourceData, error) {
	var out []resourceData
	if err := s.walk(0, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// walk visits one directory. path holds the resource IDs above it; a data
// entry at depth 3 is one language variant.
func (s *resourceSection) walk(dirOff uint32, path []uint32, out *[]resourceData) error {
	if err := s.bounds(int64(dirOff), 16); err != nil {
		return err
	}
	named := uint32(binary.LittleEndian.Uint16(s.raw[dirOff+12:]))
	ids := uint32(binary.LittleEndian.Uint16(s.raw[dirOff+14:]))
	count := named + ids
	for i := uint32(0); i < count; i++ {
		entry := dirOff + 16 + i*8
		if err := s.bounds(int64(entry), 8); err != nil {
			return err
		}
		nameField := binary.LittleEndian.Uint32(s.raw[entry:])
		offField := binary.LittleEndian.Uint32(s.raw[entry+4:])

		id := nameField
		if nameField&0x80000000 != 0 {
			name, err := s.utf16Name(nameField & 0x7fffffff)
			if err != nil {
				return err
			}
			return fmt.Errorf("named resource %q is unsupported here (Keel uses numeric IDs)", name)
		}
		nextPath := append(append([]uint32(nil), path...), id)

		if offField&0x80000000 != 0 {
			if len(nextPath) > 3 {
				return fmt.Errorf("resource tree deeper than type/name/language")
			}
			if err := s.walk(offField&0x7fffffff, nextPath, out); err != nil {
				return err
			}
			continue
		}
		if len(path) != 2 {
			return fmt.Errorf("resource data entry at depth %d, want 3", len(path))
		}
		dataOff := offField
		if err := s.bounds(int64(dataOff), 16); err != nil {
			return err
		}
		rva := binary.LittleEndian.Uint32(s.raw[dataOff:])
		size := binary.LittleEndian.Uint32(s.raw[dataOff+4:])
		if rva < s.base {
			return fmt.Errorf("resource data RVA 0x%x is below the .rsrc RVA 0x%x", rva, s.base)
		}
		start := int64(rva - s.base)
		if err := s.bounds(start, int64(size)); err != nil {
			return err
		}
		*out = append(*out, resourceData{
			typ:  path[0],
			name: path[1],
			lang: id,
			data: s.raw[start : start+int64(size)],
		})
	}
	return nil
}

func (s *resourceSection) bounds(off, size int64) error {
	if off < 0 || size < 0 || off+size > int64(len(s.raw)) {
		return fmt.Errorf("resource structure at %#x+%#x exceeds the .rsrc section (%#x bytes)", off, size, len(s.raw))
	}
	return nil
}

func (s *resourceSection) utf16Name(off uint32) (string, error) {
	if err := s.bounds(int64(off), 2); err != nil {
		return "", err
	}
	n := int(binary.LittleEndian.Uint16(s.raw[off:]))
	if err := s.bounds(int64(off)+2, int64(n*2)); err != nil {
		return "", err
	}
	units := make([]uint16, n)
	for i := 0; i < n; i++ {
		units[i] = binary.LittleEndian.Uint16(s.raw[int(off)+2+i*2:])
	}
	return string(rune16s(units)), nil
}

func rune16s(units []uint16) []rune {
	out := make([]rune, 0, len(units))
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u < 0xDC00 && i+1 < len(units) {
			lo := units[i+1]
			if lo >= 0xDC00 && lo < 0xE000 {
				out = append(out, rune(0x10000+(uint32(u-0xD800)<<10)+uint32(lo-0xDC00)))
				i++
				continue
			}
		}
		out = append(out, rune(u))
	}
	return out
}

type groupEntry struct {
	width, height, id uint16
	size              uint32
}

func groupEntries(data []byte) ([]groupEntry, error) {
	if len(data) < 6 {
		return nil, fmt.Errorf("short group icon header (%d bytes)", len(data))
	}
	if reserved := binary.LittleEndian.Uint16(data[0:]); reserved != 0 {
		return nil, fmt.Errorf("reserved field is %d, want 0", reserved)
	}
	if typ := binary.LittleEndian.Uint16(data[2:]); typ != 1 {
		return nil, fmt.Errorf("type is %d, want 1 (icon)", typ)
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count == 0 {
		return nil, fmt.Errorf("group has no entries")
	}
	if len(data) < 6+count*14 {
		return nil, fmt.Errorf("group says %d entries but has %d bytes", count, len(data))
	}
	entries := make([]groupEntry, count)
	for i := range entries {
		off := 6 + i*14
		entries[i] = groupEntry{
			width:  uint16(data[off]),
			height: uint16(data[off+1]),
			size:   binary.LittleEndian.Uint32(data[off+8:]),
			id:     binary.LittleEndian.Uint16(data[off+12:]),
		}
		if entries[i].id == 0 {
			return nil, fmt.Errorf("entry %d has icon ID 0", i)
		}
	}
	return entries, nil
}

func imageDimensions(data []byte) (w, h int, kind string, err error) {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		if len(data) < 24 {
			return 0, 0, "", fmt.Errorf("truncated PNG icon (%d bytes)", len(data))
		}
		w = int(binary.BigEndian.Uint32(data[16:]))
		h = int(binary.BigEndian.Uint32(data[20:]))
		return w, h, "png", nil
	}
	if len(data) < 40 {
		return 0, 0, "", fmt.Errorf("truncated DIB icon (%d bytes)", len(data))
	}
	header := binary.LittleEndian.Uint32(data[0:])
	if header != 40 {
		return 0, 0, "", fmt.Errorf("DIB header size %d, want 40", header)
	}
	w = int(int32(binary.LittleEndian.Uint32(data[4:])))
	hh := int(int32(binary.LittleEndian.Uint32(data[8:])))
	h = hh / 2
	if w <= 0 || h <= 0 {
		return 0, 0, "", fmt.Errorf("DIB dimensions %dx%d (declared %d)", w, h, hh)
	}
	return w, h, "dib", nil
}
