package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackPackedLabel(t *testing.T) {
	cases := []struct {
		name string
		in   uint32
		want uint32
	}{
		{"zero background", 0, 0},
		{"cell 1 mask 1", (1 << 8) | 1, 1},
		{"cell 5 mask 2", (5 << 8) | 2, 5},
		{"cell 3 mask 0 bbox bg", (3 << 8) | 0, 0},
		{"cell 10 mask 1", (10 << 8) | 1, 10},
		{"cell 255 mask 2", (255 << 8) | 2, 255},
		{"cell 1 mask 0", (1 << 8) | 0, 0},
		{"small unpadded value", 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := unpackPackedLabel(c.in); got != c.want {
				t.Errorf("unpackPackedLabel(%d) = %d, want %d", c.in, got, c.want)
			}
		})
	}
}

// 32 位格式契约：仓内样本只有 16 位单页，32 位打包格式
// (cell_index<<8 | cell_mask) 用合成 TIFF 固定解码行为，
// 包括 mask=0 的 bbox 背景与大编号，不缩窄低字节允许值。
func TestRead32BitPackedTIFF(t *testing.T) {
	pixels := []uint32{(1 << 8) | 1, (5 << 8) | 2, (3 << 8) | 0, 0, (70000 << 8) | 1, (2 << 8) | 255}
	data := buildTIFF32(3, 2, pixels)
	path := filepath.Join(t.TempDir(), "packed32.tif")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.Width != 3 || m.Height != 2 {
		t.Fatalf("尺寸应为 3x2，得到 %dx%d", m.Width, m.Height)
	}
	want := []uint32{1, 5, 0, 0, 70000, 2}
	for i, w := range want {
		if m.Labels[i] != w {
			t.Errorf("Labels[%d] = %d, want %d", i, m.Labels[i], w)
		}
	}
}

func buildTIFF32(width, height int, pixels []uint32) []byte {
	// 小端 TIFF：头 8 + IFD(2 + 9*12 + 4) 后接像素数据。
	const entries = 9
	stripOffset := 8 + 2 + entries*12 + 4
	buf := new(bytes.Buffer)
	write := func(v any) { _ = binary.Write(buf, binary.LittleEndian, v) }
	buf.WriteString("II")
	write(uint16(42))
	write(uint32(8))
	write(uint16(entries))
	entry := func(tag, typ uint16, count, value uint32) {
		write(tag)
		write(typ)
		write(count)
		write(value)
	}
	entry(256, 4, 1, uint32(width))         // ImageWidth LONG
	entry(257, 4, 1, uint32(height))        // ImageLength
	entry(258, 3, 1, 32)                    // BitsPerSample SHORT
	entry(259, 3, 1, 1)                     // Compression none
	entry(262, 3, 1, 1)                     // Photometric BlackIsZero
	entry(273, 4, 1, uint32(stripOffset))   // StripOffsets
	entry(277, 3, 1, 1)                     // SamplesPerPixel
	entry(278, 4, 1, uint32(height))        // RowsPerStrip
	entry(279, 4, 1, uint32(len(pixels)*4)) // StripByteCounts
	write(uint32(0))                        // next IFD
	for _, p := range pixels {
		write(p)
	}
	return buf.Bytes()
}
