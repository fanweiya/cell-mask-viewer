package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadSinglePageTIFF(t *testing.T) {
	path := filepath.Join("testdata", "single-page-mask.tif")
	m, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatalf("ReadTIFFMask failed: %v", err)
	}
	if m.Width != 3200 || m.Height != 2176 {
		t.Fatalf("unexpected dimensions: %dx%d", m.Width, m.Height)
	}
	if m.TotalCells != 1056 {
		t.Fatalf("unexpected cell count: %d", m.TotalCells)
	}

	opts := RenderOptions{
		Mode:        ModeOutline,
		Opacity:     0.5,
		StrokeWidth: 1,
		MaskVisible: true,
	}
	rgba := RenderInstances(m, opts, nil)
	if rgba.Bounds().Dx() != 3200 || rgba.Bounds().Dy() != 2176 {
		t.Fatalf("unexpected rendered bounds: %v", rgba.Bounds())
	}

	metrics := ComputeCellMetrics(m)
	if len(metrics) != 1056 {
		t.Fatalf("unexpected metrics count: %d", len(metrics))
	}
}

func TestReadMultiPageCropTIFF(t *testing.T) {
	path := filepath.Join("testdata", "cropped-masks.tif")
	m, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatalf("ReadTIFFMask failed: %v", err)
	}
	if m.TotalCells != 19 {
		t.Fatalf("unexpected cell count: %d", m.TotalCells)
	}
	if m.Width == 0 || m.Height == 0 {
		t.Fatalf("zero dimensions: %dx%d", m.Width, m.Height)
	}

	opts := RenderOptions{
		Mode:        ModeBoth,
		Opacity:     0.5,
		StrokeWidth: 2,
		MaskVisible: true,
		SelectedID:  1,
	}
	rgba := RenderInstances(m, opts, nil)
	if rgba.Bounds().Dx() != m.Width || rgba.Bounds().Dy() != m.Height {
		t.Fatalf("unexpected rendered bounds: %v", rgba.Bounds())
	}
}

func TestReadMultiPageTIFFWithShape(t *testing.T) {
	// 新格式：多页 TIFF 每页 metadata 含 shape 字段（单元裁剪尺寸），查看器应正常读取。
	path := filepath.Join("testdata", "organoid-masks.tif")
	m, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatalf("ReadTIFFMask failed: %v", err)
	}
	if m.Width != 3107 || m.Height != 2197 {
		t.Fatalf("unexpected dimensions: %dx%d", m.Width, m.Height)
	}
	if m.TotalCells != 40 {
		t.Fatalf("unexpected cell count: %d", m.TotalCells)
	}
}

func TestReadCorruptOrNonTIFFReturnsError(t *testing.T) {
	// Test nonexistent file
	_, err := ReadTIFFMask("nonexistent_file.tif")
	if err == nil {
		t.Fatal("expected error for nonexistent file, got nil")
	}

	// Test non-TIFF file content
	tempFile := filepath.Join(t.TempDir(), "corrupt.tif")
	if err := os.WriteFile(tempFile, []byte("this is plain text, not a tiff image"), 0644); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}

	m, err := ReadTIFFMask(tempFile)
	if err == nil {
		t.Fatal("expected error for non-TIFF file, got nil")
	}
	if m != nil {
		t.Fatal("expected nil instance map for corrupt file")
	}
}

func BenchmarkRenderInstances_Synthetic4096(b *testing.B) {
	w, h := 4096, 4096
	labels := make([]uint32, w*h)
	// Simulate ~30,000 cells
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cellIdx := (y/24)*170 + (x / 24)
			if cellIdx%3 != 0 {
				labels[y*w+x] = uint32(cellIdx + 1)
			}
		}
	}
	m := &InstanceMap{
		Width:      w,
		Height:     h,
		TotalCells: 30000,
		Labels:     labels,
	}
	opts := RenderOptions{
		Mode:        ModeBoth,
		Opacity:     0.5,
		StrokeWidth: 1,
		MaskVisible: true,
		Seed:        42,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = RenderInstances(m, opts, nil)
	}
}

func TestRenderInstances_HighIDDoesNotCrash(t *testing.T) {
	// Verify that labels with large IDs or corrupt metadata do not trigger OOM or panic
	m := &InstanceMap{
		Width:      10,
		Height:     10,
		TotalCells: 2,
		Labels:     make([]uint32, 100),
	}
	m.Labels[0] = 0xFFFFFFFF
	m.Labels[1] = 9999999
	m.Labels[2] = 1

	opts := RenderOptions{
		Mode:        ModeBoth,
		Opacity:     0.5,
		StrokeWidth: 1,
		MaskVisible: true,
		Seed:        42,
	}

	img := RenderInstances(m, opts, nil)
	if img == nil {
		t.Fatalf("expected non-nil image")
	}
}
