package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/google/tiff"
)

func sparseCopy(m *InstanceMap) *InstanceMap {
	copyMap := *m
	copyMap.Instances = append([]InstanceMask(nil), m.Instances...)
	copyMap.makeSparse()
	return &copyMap
}

func TestSparsePagesPreservePixelsMeasurementsAndOverlap(t *testing.T) {
	dense, _ := readOverlapSample(t)
	m := sparseCopy(dense)
	if m.Labels != nil || !reflect.DeepEqual(ComputeCellMetrics(dense), ComputeCellMetrics(m)) {
		t.Fatal("稀疏实例的测量或内存表示不符")
	}
	for i, original := range dense.Instances {
		instance := m.Instances[i]
		for y := 0; y < original.Height; y++ {
			for x := 0; x < original.Width; x++ {
				if instance.PixelAt(x+instance.X, y+instance.Y) != original.Pixels[y*original.Width+x] {
					t.Fatalf("实例 %d 原始像素变化：%d,%d", instance.ID, x, y)
				}
			}
		}
	}
	if !reflect.DeepEqual(InstanceIDsAt(m, 1586, 1854), []uint32{79, 97}) {
		t.Fatal("稀疏空间索引没有保留重叠实例")
	}
}

func TestSparseSinglePageMatchesActualLabelImage(t *testing.T) {
	path := filepath.Join("testdata", "single-page-mask.tif")
	dense, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	parsed, err := tiff.Parse(f, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodeSparseSinglePage(f, parsed.IFDs()[0], extractMeta(parsed.IFDs()[0]))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ComputeCellMetrics(m), ComputeCellMetrics(dense)) {
		t.Fatal("流式单页测量与原始标签不同")
	}
	var foreground int
	for _, instance := range m.Instances {
		for _, r := range instance.Runs {
			y := int(r.Y) + instance.Y
			for x := int(r.X0) + instance.X; x < int(r.X1)+instance.X; x++ {
				foreground++
				if dense.Labels[y*dense.Width+x] != instance.ID {
					t.Fatalf("单页行段像素不同：%d,%d", x, y)
				}
			}
		}
	}
	want := 0
	for _, id := range dense.Labels {
		if id != 0 {
			want++
		}
	}
	if foreground != want {
		t.Fatal("流式单页遗漏前景")
	}
}

func TestSparseViewportMatchesOriginalPixelsAtNativeScale(t *testing.T) {
	dense, _ := readOverlapSample(t)
	m := sparseCopy(dense)
	for _, mode := range []RenderMode{ModeFill, ModeOutline, ModeBoth} {
		for _, stroke := range []int{1, 2} {
			for _, selected := range []uint32{0, 79} {
				opts := RenderOptions{Mode: mode, Opacity: 0.7, StrokeWidth: stroke, Seed: 17, MaskVisible: true, SelectedID: selected}
				original := RenderInstances(dense, opts, nil)
				v := ViewportSpec{Width: 300, Height: 260, Scale: 1, OffsetX: -1450, OffsetY: -1750}
				got := RenderViewport(m, opts, nil, v)
				for y := 0; y < v.Height; y++ {
					for x := 0; x < v.Width; x++ {
						if got.RGBAAt(x, y) != original.RGBAAt(x+1450, y+1750) {
							t.Fatalf("视口原始像素不符：mode=%d stroke=%d selected=%d xy=%d,%d got=%v want=%v", mode, stroke, selected, x, y, got.RGBAAt(x, y), original.RGBAAt(x+1450, y+1750))
						}
					}
				}
			}
		}
	}
}

func TestSparseExportPreservesFullDimensionsAndPixels(t *testing.T) {
	dense, _ := readOverlapSample(t)
	m := sparseCopy(dense)
	opts := RenderOptions{Mode: ModeBoth, Opacity: 0.6, StrokeWidth: 2, MaskVisible: true}
	want := RenderInstances(dense, opts, nil)
	rendered := &renderedExport{m: m, opts: opts}
	// 使用真实图像中的区域验证分段 PNG 编码及跨行缓存。
	region := image.Rect(1450, 1750, 1750, 2010)
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, &exportRegion{Image: rendered, rect: region}); err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if rendered.Bounds() != denseImageBounds(dense) || got.Bounds().Size() != region.Size() {
		t.Fatal("原始导出尺寸变化")
	}
	for y := 0; y < region.Dy(); y++ {
		for x := 0; x < region.Dx(); x++ {
			if color.RGBAModel.Convert(got.At(x, y)) != want.RGBAAt(x+region.Min.X, y+region.Min.Y) {
				t.Fatal("分段导出改变像素")
			}
		}
	}
}

type exportRegion struct {
	image.Image
	rect image.Rectangle
}

func (r *exportRegion) Bounds() image.Rectangle       { return image.Rectangle{Max: r.rect.Size()} }
func (r *exportRegion) At(x, y int) color.Color       { return r.Image.At(x+r.rect.Min.X, y+r.rect.Min.Y) }
func denseImageBounds(m *InstanceMap) image.Rectangle { return image.Rect(0, 0, m.Width, m.Height) }

func TestSparseCanvasCachesOnlyViewportAndKeepsCoordinates(t *testing.T) {
	m, _ := readOverlapSample(t)
	app := &ViewerApp{nuiConfig: newNuxtUIConfig(), instMap: sparseCopy(m), cellMetrics: ComputeCellMetrics(m), mode: ModeBoth, opacity: 0.7, strokeWidth: 1, maskVisible: true, zoomScale: 0.2}
	app.refreshRender()
	app.fitWindow()
	tester := ui.NewTester(app.view, 1040, 860)
	_ = tester.Image()
	if app.renderedRGBA != nil || app.viewportBase == nil || app.viewportBase.Bounds().Dx() > 1040 || app.viewportBase.Bounds().Dy() > 860 {
		t.Fatal("大图缓存超过窗口范围")
	}
	before := app.viewportBase
	app.selectCell(79)
	app.viewportBitmap(app.viewportSpec)
	if app.viewportBase != before {
		t.Fatal("选择实例重复生成基础视口")
	}
	tester.Frame()
	before = app.viewportBase
	app.setZoomAt(1, 200, 180)
	tester.Frame()
	if app.viewportBase == before {
		t.Fatal("缩放没有更新可见区域")
	}
	before = app.viewportBase
	app.canvasOffset.X += 32
	app.canvasOffset.Y += 24
	tester.Frame()
	if app.viewportBase != before {
		t.Fatal("缓冲范围内平移重复绘制了视口")
	}
	app.setZoomAt(0.001, 200, 180)
	app.fitWindow()
	tester.Frame()
	if app.canvasOffset.X < 0 || app.canvasOffset.Y < 0 {
		t.Fatal("适应窗口没有恢复图像范围")
	}
}
