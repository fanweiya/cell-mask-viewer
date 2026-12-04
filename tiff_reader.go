package main

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/google/tiff"
)

// InstanceMap holds the decoded 2D instance label grid.
type InstanceMap struct {
	Width           int
	Height          int
	TotalCells      int
	Channel         string
	Labels          []uint32 // Row-major: Labels[y*Width + x]
	Instances       []InstanceMask
	CanvasSizeKnown bool
	RequiredWidth   int
	RequiredHeight  int
	Sparse          bool
	index           *maskIndex
	metrics         map[uint32]*CellMetrics
}

type tiffMetadata struct {
	CellNumber int   `json:"cell_number"`
	TotalCells int   `json:"total_cells"`
	Boxs       []int `json:"boxs"` // [tx, ty, bx, by]
	Shape      []int `json:"shape"`
	ImageShape []int `json:"image_shape"`
	Channels   any   `json:"channels"`
}

// ReadTIFFMask parses the given TIFF file using github.com/google/tiff and zlib decompression.
func ReadTIFFMask(filePath string) (*InstanceMap, error) {
	f, err := os.Open(longPath(filePath))
	if err != nil {
		return nil, fmt.Errorf("open file failed: %w", err)
	}
	defer f.Close()

	parsed, err := tiff.Parse(f, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("parse tiff failed: %w", err)
	}

	ifds := parsed.IFDs()
	if len(ifds) == 0 {
		return nil, fmt.Errorf("tiff: no IFD found in %s", filePath)
	}

	firstIFD := ifds[0]
	firstMeta := extractMeta(firstIFD)

	if len(firstMeta.Boxs) == 4 {
		return decodeMultiPageCrop(f, ifds)
	}
	return decodeSinglePage(f, firstIFD, firstMeta)
}

func extractMeta(ifd tiff.IFD) tiffMetadata {
	var meta tiffMetadata
	descField := ifd.GetField(270) // ImageDescription
	if descField == nil {
		return meta
	}
	descBytes := descField.Value().Bytes()
	cleanStr := string(bytes.TrimRight(descBytes, "\x00"))
	if len(cleanStr) > 0 {
		_ = json.Unmarshal([]byte(cleanStr), &meta)
	}
	return meta
}

func getFieldUint(ifd tiff.IFD, tagID uint16) uint32 {
	f := ifd.GetField(tagID)
	if f == nil {
		return 0
	}
	v := f.Value()
	b := v.Bytes()
	if len(b) < 2 {
		return 0
	}
	if len(b) == 2 {
		return uint32(v.Order().Uint16(b))
	}
	return v.Order().Uint32(b[:4])
}

func getFieldUintArray(ifd tiff.IFD, tagID uint16) []uint32 {
	f := ifd.GetField(tagID)
	if f == nil {
		return nil
	}
	v := f.Value()
	b := v.Bytes()
	count := int(f.Count())
	result := make([]uint32, count)

	elemSize := len(b) / count
	for i := 0; i < count; i++ {
		start := i * elemSize
		if elemSize == 2 {
			result[i] = uint32(v.Order().Uint16(b[start : start+2]))
		} else {
			result[i] = v.Order().Uint32(b[start : start+4])
		}
	}
	return result
}

func readStrips(r io.ReaderAt, ifd tiff.IFD) ([]byte, error) {
	offsets := getFieldUintArray(ifd, 273)    // StripOffsets
	byteCounts := getFieldUintArray(ifd, 279) // StripByteCounts
	compression := getFieldUint(ifd, 259)     // Compression

	var output bytes.Buffer
	for i := 0; i < len(offsets); i++ {
		stripBuf := make([]byte, byteCounts[i])
		_, err := r.ReadAt(stripBuf, int64(offsets[i]))
		if err != nil {
			return nil, fmt.Errorf("read strip offset %d failed: %w", offsets[i], err)
		}

		if compression == 8 || compression == 32946 { // Adobe Deflate / zlib
			zr, err := zlib.NewReader(bytes.NewReader(stripBuf))
			if err != nil {
				return nil, fmt.Errorf("zlib reader init failed: %w", err)
			}
			_, err = io.Copy(&output, zr)
			zr.Close()
			if err != nil {
				return nil, fmt.Errorf("zlib decompress failed: %w", err)
			}
		} else {
			output.Write(stripBuf)
		}
	}
	return output.Bytes(), nil
}

func decodeSinglePage(r io.ReaderAt, ifd tiff.IFD, meta tiffMetadata) (*InstanceMap, error) {
	width := int(getFieldUint(ifd, 256))
	height := int(getFieldUint(ifd, 257))
	if int64(width)*int64(height) > densePixelLimit {
		return decodeSparseSinglePage(r, ifd, meta)
	}
	bits := int(getFieldUint(ifd, 258))
	f256 := ifd.GetField(256)
	if f256 == nil || f256.Value() == nil {
		return nil, fmt.Errorf("missing width field (256)")
	}
	order := f256.Value().Order()

	raw, err := readStrips(r, ifd)
	if err != nil {
		return nil, err
	}
	expectedLen := width * height
	if bits == 16 {
		expectedLen *= 2
	} else if bits == 32 {
		expectedLen *= 4
	}
	if len(raw) < expectedLen {
		return nil, fmt.Errorf("strip data size %d smaller than expected %d", len(raw), expectedLen)
	}

	labels := make([]uint32, width*height)

	if bits == 16 {
		for i := 0; i < len(labels); i++ {
			labels[i] = uint32(order.Uint16(raw[i*2 : i*2+2]))
		}
	} else if bits == 32 {
		for i := 0; i < len(labels); i++ {
			labels[i] = unpackPackedLabel(order.Uint32(raw[i*4 : i*4+4]))
		}
	} else {
		for i := 0; i < len(labels); i++ {
			labels[i] = uint32(raw[i])
		}
	}

	return &InstanceMap{
		Width:           width,
		Height:          height,
		TotalCells:      meta.TotalCells,
		Labels:          labels,
		CanvasSizeKnown: true,
	}, nil
}

// unpackPackedLabel decodes a single-page uint32 mask pixel written by the
// AIsoftware2 packed format: value = (cell_index << 8) | cell_mask.
// cell_index occupies the high bits; cell_mask (0/1/2) occupies the low byte.
// Pixels with cell_mask == 0 are bbox background and decode to label 0.
func unpackPackedLabel(v uint32) uint32 {
	idx := v >> 8
	if idx > 0 && (v&0xFF) > 0 {
		return idx
	}
	return 0
}

func decodeMultiPageCrop(r io.ReaderAt, ifds []tiff.IFD) (*InstanceMap, error) {
	type cropInfo struct {
		cellNumber int
		tx, ty     int
		bw, bh     int
		mask       []byte
	}

	crops := make([]cropInfo, 0, len(ifds))
	maxX, maxY := 0, 0
	canvasWidth, canvasHeight := 0, 0
	metadata := make([]tiffMetadata, 0, len(ifds))
	instances := make([]InstanceMask, 0, len(ifds))
	seenIDs := make(map[int]bool, len(ifds))
	sparse := false

	for _, ifd := range ifds {
		meta := extractMeta(ifd)
		bw := int(getFieldUint(ifd, 256))
		bh := int(getFieldUint(ifd, 257))
		raw, err := readStrips(r, ifd)
		if err != nil {
			return nil, err
		}

		if len(meta.Boxs) != 4 || meta.CellNumber <= 0 {
			return nil, fmt.Errorf("invalid crop metadata: cell %d, bounds %v", meta.CellNumber, meta.Boxs)
		}
		if seenIDs[meta.CellNumber] {
			return nil, fmt.Errorf("duplicate crop instance ID: %d", meta.CellNumber)
		}
		seenIDs[meta.CellNumber] = true
		tx, ty := meta.Boxs[0], meta.Boxs[1]
		bx, by := meta.Boxs[2], meta.Boxs[3]
		if tx < 0 || ty < 0 || bx <= tx || by <= ty || bx-tx != bw || by-ty != bh {
			return nil, fmt.Errorf("crop %d dimensions %dx%d do not match bounds %v", meta.CellNumber, bw, bh, meta.Boxs)
		}
		if getFieldUint(ifd, 258) != 8 || len(raw) != bw*bh {
			return nil, fmt.Errorf("crop %d must contain an 8-bit mask of %dx%d pixels", meta.CellNumber, bw, bh)
		}
		if len(meta.ImageShape) > 0 {
			if len(meta.ImageShape) < 2 || meta.ImageShape[0] <= 0 || meta.ImageShape[1] <= 0 {
				return nil, fmt.Errorf("invalid image_shape: %v", meta.ImageShape)
			}
			if canvasWidth > 0 && (canvasWidth != meta.ImageShape[1] || canvasHeight != meta.ImageShape[0]) {
				return nil, fmt.Errorf("inconsistent image_shape: %v", meta.ImageShape)
			}
			canvasWidth, canvasHeight = meta.ImageShape[1], meta.ImageShape[0]
		}
		metadata = append(metadata, meta)
		instances = append(instances, InstanceMask{ID: uint32(meta.CellNumber), X: tx, Y: ty, Width: bw, Height: bh, Pixels: raw})
		if bx > maxX {
			maxX = bx
		}
		if by > maxY {
			maxY = by
		}
		if !sparse && (int64(canvasWidth)*int64(canvasHeight) > densePixelLimit || int64(maxX)*int64(maxY) > densePixelLimit) {
			sparse = true
			for i := range instances {
				instances[i].compact()
			}
			crops = nil
		} else if sparse {
			instances[len(instances)-1].compact()
		}

		if !sparse {
			crops = append(crops, cropInfo{
				cellNumber: meta.CellNumber,
				tx:         tx,
				ty:         ty,
				bw:         bw,
				bh:         bh,
				mask:       raw,
			})
		}
	}

	if maxX <= 0 || maxY <= 0 {
		return nil, fmt.Errorf("invalid crop bounding box: %dx%d", maxX, maxY)
	}
	canvasSizeKnown := canvasWidth > 0
	if canvasSizeKnown {
		if maxX > canvasWidth || maxY > canvasHeight {
			return nil, fmt.Errorf("crop bounds %dx%d exceed image_shape %dx%d", maxX, maxY, canvasWidth, canvasHeight)
		}
	} else {
		// 历史文件可能通过 shape 保存完整图像尺寸；局部页面尺寸无法确定完整画布。
		for index, meta := range metadata {
			if len(meta.Shape) >= 2 && meta.Shape[0] >= maxY && meta.Shape[1] >= maxX &&
				(meta.Shape[0] != instances[index].Height || meta.Shape[1] != instances[index].Width) {
				if canvasSizeKnown && (canvasWidth != meta.Shape[1] || canvasHeight != meta.Shape[0]) {
					return nil, fmt.Errorf("inconsistent full image shape: %v", meta.Shape)
				}
				canvasWidth, canvasHeight = meta.Shape[1], meta.Shape[0]
				canvasSizeKnown = true
			}
		}
	}
	if !canvasSizeKnown {
		canvasWidth, canvasHeight = maxX, maxY
	}
	if sparse || int64(canvasWidth)*int64(canvasHeight) > densePixelLimit {
		m := &InstanceMap{Width: canvasWidth, Height: canvasHeight, TotalCells: len(instances), Instances: instances, CanvasSizeKnown: canvasSizeKnown, RequiredWidth: maxX, RequiredHeight: maxY}
		m.makeSparse()
		return m, nil
	}

	labels := make([]uint32, canvasWidth*canvasHeight)
	for _, c := range crops {
		for row := 0; row < c.bh; row++ {
			for col := 0; col < c.bw; col++ {
				idx := row*c.bw + col
				if idx < len(c.mask) && c.mask[idx] > 0 {
					gy := c.ty + row
					gx := c.tx + col
					labels[gy*canvasWidth+gx] = uint32(c.cellNumber)
				}
			}
		}
	}

	return &InstanceMap{
		Width:           canvasWidth,
		Height:          canvasHeight,
		TotalCells:      len(crops),
		Labels:          labels,
		Instances:       instances,
		CanvasSizeKnown: canvasSizeKnown,
		RequiredWidth:   maxX,
		RequiredHeight:  maxY,
	}, nil
}
