package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"testing"
)

func TestBaseImageNames(t *testing.T) {
	for _, tc := range []struct {
		mask string
		want []string
	}{
		{"B2_01_count_FL1_multimasks.tif", []string{"B2_01_source_FL1", "B2_01_source_FL1_src"}},
		{"B2_02_count_FL1_multimasks.tif", []string{"B2_02_source_FL1", "B2_02_source_FL1_src"}},
		{"B2_01_count_BF_multimasks.tif", []string{"B2_01_source_BF", "B2_01_source_BF_src"}},
		{"B2_13_source_BF_mask_multimasks.tif", []string{"B2_13_source_BF"}},
		{"B12_01_source_BF_src (13)_mask.tif", []string{"B12_01_source_BF_src (13)"}},
	} {
		if got := baseImageNames(tc.mask); !slices.Equal(got, tc.want) {
			t.Errorf("%s 的底图候选名称为 %q，期望 %q", tc.mask, got, tc.want)
		}
	}
}

func organoidCanvasMask(t *testing.T) *InstanceMap {
	t.Helper()
	m, err := ReadTIFFMask(filepath.Join("testdata", "organoid-canvas", "sample_mask.tif"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func organoidBaseImage(t *testing.T) image.Image {
	t.Helper()
	img, err := readBaseImage(filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestOrganoidCropCoordinatesMatchIndependentReconstruction(t *testing.T) {
	m := organoidCanvasMask(t)
	if m.Width != 2031 || m.Height != 2153 || m.TotalCells != 94 || m.CanvasSizeKnown {
		t.Fatalf("真实 TIFF 的尺寸信息不符：%dx%d, %d, known=%v", m.Width, m.Height, m.TotalCells, m.CanvasSizeKnown)
	}
	raw := make([]byte, len(m.Labels)*4)
	for i, label := range m.Labels {
		binary.LittleEndian.PutUint32(raw[i*4:i*4+4], label)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(raw))
	if got != "ab24054263420ef865fc1b88ec2c1aba84a1db591fb9ba1a4c29d90c8bcf2486" {
		t.Fatalf("标签坐标与 tifffile 独立重建结果不同：%s", got)
	}
}

func TestOrganoidAutoBaseImagePreservesFullCanvas(t *testing.T) {
	path := filepath.Join("testdata", "organoid-canvas", "sample_mask.tif")
	basePath, err := findBaseImage(path)
	if err != nil {
		t.Fatal(err)
	}
	if basePath != filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg") {
		t.Fatalf("没有匹配 labelme 原图：%s", basePath)
	}
	app := &ViewerApp{mode: ModeBoth, opacity: 0.5, zoomScale: 1, maskVisible: true}
	app.loadMask(path)
	if app.baseImage == nil || app.instMap.Width != 3021 || app.instMap.Height != 2941 {
		t.Fatalf("没有恢复完整原图画布：%s", app.statusText)
	}
	before := organoidCanvasMask(t)
	assertCanvasCoordinates(t, before, app.instMap)
	if app.renderedRGBA.Bounds() != image.Rect(0, 0, 3021, 2941) {
		t.Fatalf("渲染尺寸不符：%v", app.renderedRGBA.Bounds())
	}
	// 原图右下区域超出全部实例范围，导出仍应保留这些原始像素。
	for _, point := range []image.Point{{2900, 2800}, {2500, 2600}, {100, 2800}} {
		want := color.RGBAModel.Convert(app.baseImage.At(point.X, point.Y)).(color.RGBA)
		if got := app.renderedRGBA.RGBAAt(point.X, point.Y); got != want {
			t.Fatalf("完整底图像素不同：%v，%v != %v", point, got, want)
		}
	}
}

func assertCanvasCoordinates(t *testing.T, before, after *InstanceMap) {
	t.Helper()
	for row := 0; row < before.Height; row++ {
		for column := 0; column < before.Width; column++ {
			if before.Labels[row*before.Width+column] != after.Labels[row*after.Width+column] {
				t.Fatalf("实例坐标变化：(%d,%d)", column, row)
			}
		}
	}
	beforeMetrics, afterMetrics := ComputeCellMetrics(before), ComputeCellMetrics(after)
	if len(beforeMetrics) != len(afterMetrics) || before.TotalCells != after.TotalCells {
		t.Fatal("画布尺寸调整后实例数量变化")
	}
	for id, cell := range beforeMetrics {
		got, exists := afterMetrics[id]
		if !exists || *got != *cell {
			t.Fatalf("画布尺寸调整后实例测量变化：%d", id)
		}
	}
}

func TestOrganoidManualBaseImagePreservesCoordinates(t *testing.T) {
	before := organoidCanvasMask(t)
	app := &ViewerApp{instMap: before, mode: ModeBoth, opacity: 0.5, zoomScale: 1, maskVisible: true}
	app.handlePath(filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg"))
	if app.baseImage == nil || app.instMap.Width != 3021 || app.instMap.Height != 2941 {
		t.Fatalf("手动底图没有恢复完整画布：%s", app.statusText)
	}
	assertCanvasCoordinates(t, before, app.instMap)
}

func TestOrganoidRejectsBaseImageThatCannotContainMasks(t *testing.T) {
	m := organoidCanvasMask(t)
	base := organoidBaseImage(t).(*image.YCbCr)
	for _, rectangle := range []image.Rectangle{
		image.Rect(0, 0, m.Width-1, m.Height),
		image.Rect(0, 0, m.Width, m.Height-1),
	} {
		if _, err := maskWithBaseImage(m, base.SubImage(rectangle)); err == nil {
			t.Fatalf("接受了无法包含全部掩码的底图：%v", rectangle)
		}
	}
}

func TestSingleCroppedPageRestoresOriginalCoordinates(t *testing.T) {
	for _, sample := range []struct {
		file          string
		width, height int
		known         bool
	}{
		{"single-crop.tif", 1560, 1150, false},
		{"single-crop-image-shape.tif", 3021, 2941, true},
		{"single-crop-legacy-shape.tif", 3021, 2941, true},
	} {
		t.Run(sample.file, func(t *testing.T) {
			m, err := ReadTIFFMask(filepath.Join("testdata", "organoid-canvas", sample.file))
			if err != nil {
				t.Fatal(err)
			}
			if m.Width != sample.width || m.Height != sample.height || m.CanvasSizeKnown != sample.known {
				t.Fatalf("裁剪页画布尺寸不符：%dx%d, known=%v", m.Width, m.Height, m.CanvasSizeKnown)
			}
			metrics := ComputeCellMetrics(m)
			cell := metrics[1]
			if len(metrics) != 1 || cell == nil || cell.Area != 17411 || cell.MinX != 1421 || cell.MinY != 964 || cell.MaxX != 1559 || cell.MaxY != 1149 {
				t.Fatalf("真实单实例裁剪页坐标不符：%+v", cell)
			}
			if m.Labels[964*m.Width+1518] != 1 || m.Labels[0] != 0 {
				t.Fatal("单实例裁剪页没有按原坐标放置")
			}
		})
	}
}
