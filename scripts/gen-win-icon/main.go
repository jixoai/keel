// Command gen-win-icon turns the product PNG into the Windows icon resource
// the Go linker embeds in every windows/amd64 Keel executable.
//
// The outer `keel.exe` / `keel-full.exe` / `keel-lite.exe` is a Go console PE;
// the NSH window client's `Keel.exe` is a different binary and its icon never
// reaches Explorer, the taskbar or a Start Menu shortcut. This generator writes
// cmd/keel/rsrc_windows_amd64.syso, which the Go toolchain links into the
// package for windows/amd64 only.
//
// It is pure Go on purpose: no ImageMagick, windres or Windows SDK is needed,
// so the committed resource can be rebuilt byte-for-byte on macOS or Linux:
//
//	go run ./scripts/gen-win-icon
//
// The output contains RT_ICON images at 16-256 px and one RT_GROUP_ICON. Sizes
// up to 64 px are 32-bit DIBs for maximum shell compatibility; 128 and 256 px
// are PNG-compressed, which Vista and later read.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// winIconSizes are the icon sizes written to the resource, largest first.
// Explorer, the taskbar, Alt-Tab and the Start Menu pick the closest one.
var winIconSizes = []int{256, 128, 64, 48, 32, 24, 16}

const (
	coffMachineAMD64 = 0x8664
	rtIcon           = 3
	rtGroupIcon      = 14
	langEnUS         = 1033

	scnInitData          = 0x00000040
	scnAlign4            = 0x00300000
	scnMemRead           = 0x40000000
	fileLineNumsStripped = 0x00000004
)

func main() {
	root, err := repoRoot()
	if err != nil {
		fatal(err)
	}
	source := flag.String("source", filepath.Join(root, "web", "icon.png"), "square source PNG")
	out := flag.String("out", filepath.Join(root, "cmd", "keel", "rsrc_windows_amd64.syso"), "COFF resource object to write")
	icoOut := flag.String("ico", "", "optional ICO path to also write")
	flag.Parse()

	img, err := loadPNG(*source)
	if err != nil {
		fatal(err)
	}
	if img.Bounds().Dx() != img.Bounds().Dy() {
		fatal(fmt.Errorf("%s: icon must be square, got %dx%d", *source, img.Bounds().Dx(), img.Bounds().Dy()))
	}

	images := make([]icoImage, 0, len(winIconSizes))
	for _, size := range winIconSizes {
		resized := resizeArea(img, size)
		data, kind, err := encodeIconEntry(resized, size)
		if err != nil {
			fatal(fmt.Errorf("%dpx: %w", size, err))
		}
		images = append(images, icoImage{size: size, data: data, kind: kind})
	}

	ico := buildICO(images)
	section, relocs := buildResourceSection(images, buildGroupIcon(images))
	obj := buildCOFF(section, relocs)

	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(*out, obj, 0o644); err != nil {
		fatal(err)
	}
	if *icoOut != "" {
		if err := os.WriteFile(*icoOut, ico, 0o644); err != nil {
			fatal(err)
		}
	}
	fmt.Printf("wrote %s (%d bytes, %d icons; ICO view %d bytes)\n", *out, len(obj), len(images), len(ico))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gen-win-icon:", err)
	os.Exit(1)
}

// repoRoot walks up from the working directory to the module root so the
// documented `go run ./scripts/gen-win-icon` invocation works from any
// subdirectory of the checkout.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			if bytes.Contains(data, []byte("module github.com/jixoai/keel")) {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("cannot find the keel module root above %s", dir)
		}
		dir = parent
	}
}

func loadPNG(path string) (*image.NRGBA, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := decoded.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			out.Set(x, y, decoded.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return out, nil
}

// resizeArea averages every source pixel covered by a destination pixel,
// weighted by the exact overlap. That is the right filter for large reductions
// (1024 px to 16 px) where nearest-neighbour or a 2-tap bilinear would alias.
func resizeArea(src *image.NRGBA, size int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xScale := float64(sw) / float64(size)
	yScale := float64(sh) / float64(size)
	for dy := 0; dy < size; dy++ {
		y0, y1 := float64(dy)*yScale, float64(dy+1)*yScale
		sy0, sy1 := clampIndex(int(math.Floor(y0)), sh), clampIndex(int(math.Ceil(y1)), sh)
		for dx := 0; dx < size; dx++ {
			x0, x1 := float64(dx)*xScale, float64(dx+1)*xScale
			sx0, sx1 := clampIndex(int(math.Floor(x0)), sw), clampIndex(int(math.Ceil(x1)), sw)
			var red, green, blue, alpha, weight float64
			for sy := sy0; sy < sy1; sy++ {
				wy := math.Min(float64(sy+1), y1) - math.Max(float64(sy), y0)
				if wy <= 0 {
					continue
				}
				row := src.Pix[sy*src.Stride:]
				for sx := sx0; sx < sx1; sx++ {
					wx := math.Min(float64(sx+1), x1) - math.Max(float64(sx), x0)
					if wx <= 0 {
						continue
					}
					w := wx * wy
					i := sx * 4
					red += float64(row[i]) * w
					green += float64(row[i+1]) * w
					blue += float64(row[i+2]) * w
					alpha += float64(row[i+3]) * w
					weight += w
				}
			}
			if weight == 0 {
				continue
			}
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: clampByte(red / weight),
				G: clampByte(green / weight),
				B: clampByte(blue / weight),
				A: clampByte(alpha / weight),
			})
		}
	}
	return dst
}

func clampIndex(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}

func clampByte(v float64) uint8 {
	r := math.Round(v)
	if r < 0 {
		return 0
	}
	if r > 255 {
		return 255
	}
	return uint8(r)
}

// icoImage is one RT_ICON payload. kind is "dib" or "png" and is only used for
// the generation report and the group icon's bit count stays 32 either way.
type icoImage struct {
	size int
	data []byte
	kind string
}

func encodeIconEntry(img *image.NRGBA, size int) ([]byte, string, error) {
	// PNG-compressed entries keep the 128/256 px images small; the shell has
	// read PNG icon entries since Vista.
	if size >= 128 {
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestCompression}
		if err := enc.Encode(&buf, img); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "png", nil
	}
	return encodeDIB(img, size), "dib", nil
}

// encodeDIB writes a 32-bit bottom-up BITMAPINFOHEADER image plus the 1-bit
// AND mask the ICO format requires. Windows uses the alpha channel; the mask
// only carries fully transparent pixels for older consumers.
func encodeDIB(img *image.NRGBA, size int) []byte {
	xorRow := size * 4
	maskRow := ((size + 31) / 32) * 4
	data := make([]byte, 40+xorRow*size+maskRow*size)
	binary.LittleEndian.PutUint32(data[0:], 40)             // biSize
	binary.LittleEndian.PutUint32(data[4:], uint32(size))   // biWidth
	binary.LittleEndian.PutUint32(data[8:], uint32(size*2)) // biHeight: XOR + AND
	binary.LittleEndian.PutUint16(data[12:], 1)             // biPlanes
	binary.LittleEndian.PutUint16(data[14:], 32)            // biBitCount
	binary.LittleEndian.PutUint32(data[16:], 0)             // BI_RGB
	binary.LittleEndian.PutUint32(data[20:], uint32(xorRow*size+maskRow*size))

	mask := 40 + xorRow*size
	for y := 0; y < size; y++ {
		srcY := size - 1 - y
		for x := 0; x < size; x++ {
			src := img.Pix[srcY*img.Stride+x*4:]
			dst := 40 + y*xorRow + x*4
			data[dst] = src[2]   // B
			data[dst+1] = src[1] // G
			data[dst+2] = src[0] // R
			data[dst+3] = src[3] // A
			if src[3] == 0 {
				data[mask+y*maskRow+x/8] |= 0x80 >> (uint(x) % 8)
			}
		}
	}
	return data
}

func buildICO(images []icoImage) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // icon
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(images)))
	offset := 6 + 16*len(images)
	for _, img := range images {
		dim := byte(img.size)
		if img.size == 256 {
			dim = 0
		}
		buf.WriteByte(dim)
		buf.WriteByte(dim)
		buf.WriteByte(0) // palette count
		buf.WriteByte(0) // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(img.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(offset))
		offset += len(img.data)
	}
	for _, img := range images {
		buf.Write(img.data)
	}
	return buf.Bytes()
}

// buildGroupIcon writes the RT_GROUP_ICON payload: the directory that tells
// Windows which RT_ICON IDs form one icon and at which sizes.
func buildGroupIcon(images []icoImage) []byte {
	data := make([]byte, 6+14*len(images))
	binary.LittleEndian.PutUint16(data[2:], 1) // type: icon
	binary.LittleEndian.PutUint16(data[4:], uint16(len(images)))
	for i, img := range images {
		off := 6 + i*14
		dim := byte(img.size)
		if img.size == 256 {
			dim = 0
		}
		data[off] = dim   // width
		data[off+1] = dim // height
		data[off+2] = 0   // color count
		data[off+3] = 0   // reserved
		binary.LittleEndian.PutUint16(data[off+4:], 1)
		binary.LittleEndian.PutUint16(data[off+6:], 32)
		binary.LittleEndian.PutUint32(data[off+8:], uint32(len(img.data)))
		binary.LittleEndian.PutUint16(data[off+12:], uint16(i+1))
	}
	return data
}

// buildResourceSection lays out the IMAGE_RESOURCE_DIRECTORY tree. Directory
// offsets are relative to the section; each IMAGE_RESOURCE_DATA_ENTRY's
// OffsetToData is an RVA, so it starts as the section-relative blob offset and
// gets a relocation that the Go linker rewrites to sectionRVA+offset.
func buildResourceSection(images []icoImage, group []byte) ([]byte, []int) {
	n := len(images)
	rootSize := 16 + 2*8
	iconTypeSize := 16 + n*8
	groupTypeSize := 16 + 8
	nameDirSize := 16 + 8

	offRoot := 0
	offIconType := offRoot + rootSize
	offGroupType := offIconType + iconTypeSize
	offIconNames := offGroupType + groupTypeSize
	offGroupName := offIconNames + n*nameDirSize
	offDataEntries := offGroupName + nameDirSize
	offGroupEntry := offDataEntries + n*16
	offBlobs := offGroupEntry + 16
	if rem := offBlobs % 4; rem != 0 {
		offBlobs += 4 - rem
	}

	blobOffsets := make([]int, n)
	next := offBlobs
	for i, img := range images {
		next = align4(next)
		blobOffsets[i] = next
		next += len(img.data)
	}
	groupOffset := align4(next)

	data := make([]byte, groupOffset+len(group))

	putDir := func(off int, named, ids int) {
		binary.LittleEndian.PutUint16(data[off+12:], uint16(named))
		binary.LittleEndian.PutUint16(data[off+14:], uint16(ids))
	}
	putEntry := func(off int, name, target uint16, isDir bool) {
		binary.LittleEndian.PutUint32(data[off:], uint32(name))
		v := uint32(target)
		if isDir {
			v |= 0x80000000
		}
		binary.LittleEndian.PutUint32(data[off+4:], v)
	}

	// Root: RT_ICON (3) then RT_GROUP_ICON (14), sorted by ID.
	putDir(offRoot, 0, 2)
	putEntry(offRoot+16, rtIcon, uint16(offIconType), true)
	putEntry(offRoot+24, rtGroupIcon, uint16(offGroupType), true)

	// RT_ICON -> names 1..n -> language 1033 -> data entry.
	putDir(offIconType, 0, n)
	for i := range images {
		putEntry(offIconType+16+i*8, uint16(i+1), uint16(offIconNames+i*nameDirSize), true)
	}
	for i := range images {
		dir := offIconNames + i*nameDirSize
		putDir(dir, 0, 1)
		putEntry(dir+16, langEnUS, uint16(offDataEntries+i*16), false)
	}

	// RT_GROUP_ICON -> name 1 -> language 1033 -> data entry.
	putDir(offGroupType, 0, 1)
	putEntry(offGroupType+16, 1, uint16(offGroupName), true)
	putDir(offGroupName, 0, 1)
	putEntry(offGroupName+16, langEnUS, uint16(offGroupEntry), false)

	relocs := make([]int, 0, n+1)
	for i, img := range images {
		entry := offDataEntries + i*16
		binary.LittleEndian.PutUint32(data[entry:], uint32(blobOffsets[i]))
		binary.LittleEndian.PutUint32(data[entry+4:], uint32(len(img.data)))
		copy(data[blobOffsets[i]:], img.data)
		relocs = append(relocs, entry)
	}
	binary.LittleEndian.PutUint32(data[offGroupEntry:], uint32(groupOffset))
	binary.LittleEndian.PutUint32(data[offGroupEntry+4:], uint32(len(group)))
	copy(data[groupOffset:], group)
	relocs = append(relocs, offGroupEntry)

	return data, relocs
}

func align4(v int) int {
	if rem := v % 4; rem != 0 {
		return v + 4 - rem
	}
	return v
}

// buildCOFF mirrors the object GNU windres emits for a lone `1 ICON "x.ico"`
// resource: one .rsrc section, a section symbol and ADDR32NB relocations for
// each data entry RVA.
func buildCOFF(section []byte, relocs []int) []byte {
	const headerSize = 20
	const sectionHeaderSize = 40
	dataOff := headerSize + sectionHeaderSize
	relocOff := dataOff + len(section)
	symOff := relocOff + len(relocs)*10

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(coffMachineAMD64))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                    // sections
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                    // timestamp: reproducible
	_ = binary.Write(&buf, binary.LittleEndian, uint32(symOff))               // symbol table
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))                    // symbols
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))                    // optional header size
	_ = binary.Write(&buf, binary.LittleEndian, uint16(fileLineNumsStripped)) // characteristics

	var name [8]byte
	copy(name[:], ".rsrc")
	buf.Write(name[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                                // virtual size
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                                // virtual address
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(section)))                     // raw size
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataOff))                          // raw pointer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(relocOff))                         // reloc pointer
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                                // line number pointer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(relocs)))                      // relocation count
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))                                // line number count
	_ = binary.Write(&buf, binary.LittleEndian, uint32(scnMemRead|scnInitData|scnAlign4)) // flags

	buf.Write(section)

	for _, off := range relocs {
		_ = binary.Write(&buf, binary.LittleEndian, uint32(off)) // virtual address
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0))   // section symbol
		_ = binary.Write(&buf, binary.LittleEndian, uint16(3))   // IMAGE_REL_AMD64_ADDR32NB
	}

	// Section symbol: ".rsrc", value 0, section 1, type 0, static, no aux.
	buf.Write(name[:])
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // value
	_ = binary.Write(&buf, binary.LittleEndian, int16(1))  // section number
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // type
	buf.WriteByte(3)                                       // IMAGE_SYM_CLASS_STATIC
	buf.WriteByte(0)                                       // number of aux symbols

	// COFF string table: a 4-byte length with no strings.
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
	return buf.Bytes()
}
