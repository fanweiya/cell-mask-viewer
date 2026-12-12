package main

import (
	"crypto/sha256"
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestEngineeringDenseViewportPixels(t *testing.T) {
	m, err := ReadTIFFMask(filepath.Join("testdata", "single-page-mask.tif"))
	if err != nil {
		t.Fatal(err)
	}
	opts := RenderOptions{Mode: ModeBoth, Opacity: 0.7, StrokeWidth: 2, Seed: 17, MaskVisible: true}
	v := ViewportSpec{Width: 640, Height: 480, Scale: 1, OffsetX: -1000, OffsetY: -800}
	full, got := RenderInstances(m, opts, nil), RenderViewport(m, opts, nil, v)
	for y := 0; y < v.Height; y++ {
		for x := 0; x < v.Width; x++ {
			if got.RGBAAt(x, y) != full.RGBAAt(x+1000, y+800) {
				t.Fatalf("真实标签图视口像素变化：%d,%d", x, y)
			}
		}
	}
	t.Logf("real_mask=%dx%d instances=%d viewport_sha256=%x", m.Width, m.Height, m.TotalCells, sha256.Sum256(got.Pix))
}

func TestEngineeringViewportRejectsNonFiniteScale(t *testing.T) {
	m, err := ReadTIFFMask(filepath.Join("testdata", "single-page-mask.tif"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("NaN视口缩放未在API入口拒绝")
		}
	}()
	RenderViewport(m, RenderOptions{}, nil, ViewportSpec{Width: 64, Height: 48, Scale: math.NaN()})
}

func TestEngineeringDenseViewportWithRealBaseImage(t *testing.T) {
	original, _ := readOverlapSample(t)
	m := *original
	m.Instances = nil
	f, err := os.Open(filepath.Join("testdata", "overlap", "labelme", "b6.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	base, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []RenderMode{ModeFill, ModeOutline, ModeBoth} {
		opts := RenderOptions{Mode: mode, Opacity: 0.7, StrokeWidth: 2, Seed: 17, MaskVisible: true, SelectedID: 79}
		full := RenderInstances(&m, opts, base)
		for _, v := range []ViewportSpec{
			{Width: 400, Height: 320, Scale: 1, OffsetX: -1450, OffsetY: -1750},
			{Width: 400, Height: 320, Scale: 0.75, OffsetX: -1087.25, OffsetY: -1312.75},
			{Width: 400, Height: 320, Scale: 2, OffsetX: 17, OffsetY: 23},
		} {
			got := RenderViewport(&m, opts, base, v)
			for y := 0; y < v.Height; y++ {
				for x := 0; x < v.Width; x++ {
					sx := int(math.Floor((float64(x) + 0.5 - v.OffsetX) / v.Scale))
					sy := int(math.Floor((float64(y) + 0.5 - v.OffsetY) / v.Scale))
					if image.Pt(sx, sy).In(full.Bounds()) && got.RGBAAt(x, y) != full.RGBAAt(sx, sy) {
						t.Fatalf("真实底图合成像素变化：mode=%d scale=%g xy=%d,%d", mode, v.Scale, x, y)
					}
				}
			}
		}
	}
}

func TestEngineeringInvalidRenderParameters(t *testing.T) {
	m, err := ReadTIFFMask(filepath.Join("testdata", "single-page-mask.tif"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		view ViewportSpec
		opts RenderOptions
	}{
		{"infinite_offset", ViewportSpec{Width: 64, Height: 48, Scale: 1, OffsetX: math.Inf(1)}, RenderOptions{}},
		{"overflow", ViewportSpec{Width: int(^uint(0) >> 1), Height: 48, Scale: 1}, RenderOptions{}},
		{"nan_opacity", ViewportSpec{Width: 64, Height: 48, Scale: 1}, RenderOptions{Opacity: math.NaN()}},
		{"invalid_mode", ViewportSpec{Width: 64, Height: 48, Scale: 1}, RenderOptions{Mode: RenderMode(99)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("无效渲染参数未被拒绝")
				}
			}()
			RenderViewport(m, test.opts, nil, test.view)
		})
	}
}

func BenchmarkEngineeringDenseViewport(b *testing.B) {
	m, err := ReadTIFFMask(filepath.Join("testdata", "single-page-mask.tif"))
	if err != nil {
		b.Fatal(err)
	}
	opts := RenderOptions{Mode: ModeBoth, Opacity: 0.7, StrokeWidth: 2, Seed: 17, MaskVisible: true}
	v := ViewportSpec{Width: 640, Height: 480, Scale: 1, OffsetX: -1000, OffsetY: -800}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		result := RenderViewport(m, opts, nil, v)
		if result.Bounds() != image.Rect(0, 0, 640, 480) {
			b.Fatal("视口尺寸变化")
		}
	}
}
