package main

import (
	"compress/zlib"
	"fmt"
	"io"
	"slices"

	"github.com/google/tiff"
)

func decodeSparseSinglePage(reader io.ReaderAt, ifd tiff.IFD, meta tiffMetadata) (*InstanceMap, error) {
	w, h := int(getFieldUint(ifd, 256)), int(getFieldUint(ifd, 257))
	bits := int(getFieldUint(ifd, 258))
	if w <= 0 || h <= 0 || (bits != 8 && bits != 16 && bits != 32) {
		return nil, fmt.Errorf("unsupported label dimensions or bit depth: %dx%d, %d", w, h, bits)
	}
	if samples := getFieldUint(ifd, 277); samples > 1 {
		return nil, fmt.Errorf("label TIFF must have one sample per pixel")
	}
	if predictor := getFieldUint(ifd, 317); predictor > 1 {
		return nil, fmt.Errorf("unsupported label TIFF predictor: %d", predictor)
	}
	order := ifd.GetField(256).Value().Order()
	valueAt := func(row []byte, x int) (uint32, byte) {
		switch bits {
		case 16:
			return uint32(order.Uint16(row[x*2:])), 1
		case 32:
			value := order.Uint32(row[x*4:])
			return unpackPackedLabel(value), byte(value)
		default:
			return uint32(row[x]), 1
		}
	}
	byID := make(map[uint32]*InstanceMask)
	var ids []uint32
	err := readLabelRows(reader, ifd, w*(bits/8), h, func(y int, row []byte) {
		for x := 0; x < w; {
			id, flag := valueAt(row, x)
			start := x
			x++
			for x < w {
				next, nextFlag := valueAt(row, x)
				if next != id || nextFlag != flag {
					break
				}
				x++
			}
			if id == 0 {
				continue
			}
			instance := byID[id]
			if instance == nil {
				instance = &InstanceMask{ID: id, X: start, Y: y, Width: x - start, Height: 1}
				byID[id] = instance
				ids = append(ids, id)
			}
			x1 := max(instance.X+instance.Width, x)
			instance.X = min(instance.X, start)
			instance.Width = x1 - instance.X
			instance.Height = y - instance.Y + 1
			instance.Runs = append(instance.Runs, maskRun{int32(y), int32(start), int32(x), flag})
		}
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(ids)
	m := &InstanceMap{Width: w, Height: h, TotalCells: meta.TotalCells, CanvasSizeKnown: true, Sparse: true}
	for _, id := range ids {
		instance := byID[id]
		for i := range instance.Runs {
			r := &instance.Runs[i]
			r.Y -= int32(instance.Y)
			r.X0 -= int32(instance.X)
			r.X1 -= int32(instance.X)
		}
		m.Instances = append(m.Instances, *instance)
	}
	m.buildIndex()
	m.metrics = computeMaskMetrics(m.Instances)
	return m, nil
}

func readLabelRows(reader io.ReaderAt, ifd tiff.IFD, rowBytes, height int, visit func(int, []byte)) error {
	offsets, counts := getFieldUintArray(ifd, 273), getFieldUintArray(ifd, 279)
	rows := int(getFieldUint(ifd, 278))
	if rows <= 0 {
		rows = height
	}
	if len(offsets) != (height+rows-1)/rows || len(offsets) != len(counts) {
		return fmt.Errorf("label TIFF strips do not cover %d rows", height)
	}
	compression := getFieldUint(ifd, 259)
	if compression != 1 && compression != 8 && compression != 32946 {
		return fmt.Errorf("unsupported label TIFF compression: %d", compression)
	}
	row := make([]byte, rowBytes)
	for i, offset := range offsets {
		section := io.NewSectionReader(reader, int64(offset), int64(counts[i]))
		var input io.Reader = section
		var compressed io.ReadCloser
		if compression != 1 {
			var err error
			compressed, err = zlib.NewReader(section)
			if err != nil {
				return err
			}
			input = compressed
		}
		for y := i * rows; y < min(height, (i+1)*rows); y++ {
			if _, err := io.ReadFull(input, row); err != nil {
				if compressed != nil {
					compressed.Close()
				}
				return fmt.Errorf("read label row %d: %w", y, err)
			}
			visit(y, row)
		}
		if compressed != nil {
			// 读取结尾以校验压缩数据的校验和。
			if n, err := io.Copy(io.Discard, compressed); err != nil || n != 0 {
				compressed.Close()
				return fmt.Errorf("invalid label strip length or checksum: %d, %v", n, err)
			}
			if err := compressed.Close(); err != nil {
				return err
			}
		}
	}
	return nil
}
