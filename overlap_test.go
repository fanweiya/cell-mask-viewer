package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

type outlineGolden struct {
	Count         int    `json:"count"`
	SHA256XY      string `json:"sha256_xy_u32le"`
	SHA256Compact string `json:"sha256_compact_u8"`
}

type instanceGolden struct {
	ID       uint32        `json:"id"`
	Origin   [2]int        `json:"origin_xy"`
	Size     [2]int        `json:"size_wh"`
	BBox     [4]int        `json:"bbox_xyxy_exclusive"`
	Area     int           `json:"area"`
	Centroid [2]float64    `json:"centroid_xy"`
	MaskSHA  string        `json:"mask_sha256_u8"`
	Outline1 outlineGolden `json:"outline_1px"`
	Outline2 outlineGolden `json:"outline_2px"`
}

type overlapGolden struct {
	SourceSHA string           `json:"source_sha256"`
	Instances []instanceGolden `json:"instances"`
	Outlines  map[string]struct {
		Union outlineGolden `json:"original_union"`
	} `json:"outlines"`
}

func readOverlapSample(t *testing.T) (*InstanceMap, overlapGolden) {
	t.Helper()
	path := filepath.Join("testdata", "overlap", "b6_mask.tif")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	goldenRaw, err := os.ReadFile(filepath.Join("testdata", "overlap", "b6-instance-golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden overlapGolden
	if err := json.Unmarshal(goldenRaw, &golden); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != golden.SourceSHA {
		t.Fatal("B6 TIFF 与独立 Python 计算所用文件不同")
	}
	m, err := ReadTIFFMask(path)
	if err != nil {
		t.Fatal(err)
	}
	return m, golden
}

func outlinePointHash(instance InstanceMask, width int) (string, int) {
	var points []byte
	for y := instance.Y; y < instance.Y+instance.Height; y++ {
		for x := instance.X; x < instance.X+instance.Width; x++ {
			if instance.IsEdge(x, y, width) {
				points = binary.LittleEndian.AppendUint32(points, uint32(x))
				points = binary.LittleEndian.AppendUint32(points, uint32(y))
			}
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(points)), len(points) / 8
}

func TestOverlapInstancesPreserveAllOriginalMasksAndMeasurements(t *testing.T) {
	m, golden := readOverlapSample(t)
	if len(m.Instances) != 102 || len(golden.Instances) != 102 {
		t.Fatalf("原始实例数量不符：%d", len(m.Instances))
	}
	metrics := ComputeCellMetrics(m)
	if len(metrics) != 102 {
		t.Fatalf("原始测量数量不符：%d", len(metrics))
	}
	for index, want := range golden.Instances {
		instance := m.Instances[index]
		if instance.ID != want.ID || [2]int{instance.X, instance.Y} != want.Origin || [2]int{instance.Width, instance.Height} != want.Size {
			t.Fatalf("原始实例页面坐标变化：%d", want.ID)
		}
		if fmt.Sprintf("%x", sha256.Sum256(instance.Pixels)) != want.MaskSHA {
			t.Fatalf("原始实例页面像素变化：%d", want.ID)
		}
		cell := metrics[want.ID]
		if cell == nil || cell.Area != want.Area || [4]int{cell.MinX, cell.MinY, cell.MaxX + 1, cell.MaxY + 1} != want.BBox ||
			math.Abs(cell.CentroidX-want.Centroid[0]) > 1e-9 || math.Abs(cell.CentroidY-want.Centroid[1]) > 1e-9 {
			t.Fatalf("实例 %d 测量与独立 Python 结果不同：%+v", want.ID, cell)
		}
		for width, outline := range map[int]outlineGolden{1: want.Outline1, 2: want.Outline2} {
			hash, count := outlinePointHash(instance, width)
			if count != outline.Count || hash != outline.SHA256XY {
				t.Fatalf("实例 %d 描边宽度 %d 与原 mask 边缘不同：%d, %s", want.ID, width, count, hash)
			}
		}
	}
	flat := *m
	flat.Instances = nil
	if ComputeCellMetrics(&flat)[79].Area != 22 || metrics[79].Area != 31354 {
		t.Fatal("79 号实例测量没有使用完整原 mask")
	}
}

func TestOverlapOutlineUsesOnlyOriginalMaskEdges(t *testing.T) {
	m, golden := readOverlapSample(t)
	background := color.RGBA{R: 20, G: 20, B: 24, A: 255}
	for _, mode := range []RenderMode{ModeOutline, ModeBoth} {
		for _, width := range []int{1, 2} {
			options := RenderOptions{Mode: mode, ColorMode: ColorUniform, Opacity: 0.6, StrokeWidth: width, MaskVisible: true}
			rendered := RenderInstances(m, options, nil)
			outlineColor := GoldenRatioColor(1, 0)
			mask := make([]byte, m.Width*m.Height)
			count := 0
			for y := 0; y < m.Height; y++ {
				for x := 0; x < m.Width; x++ {
					pixel := rendered.RGBAAt(x, y)
					if pixel.A != 255 {
						t.Fatal("逐实例渲染输出没有正确完成透明度混合")
					}
					if pixel == outlineColor {
						mask[y*m.Width+x] = 1
						count++
					} else if mode == ModeOutline && pixel != background {
						t.Fatalf("轮廓模式出现原 mask 边缘以外的颜色：%d,%d", x, y)
					}
				}
			}
			want := golden.Outlines[fmt.Sprint(width)].Union
			if count != want.Count || fmt.Sprintf("%x", sha256.Sum256(mask)) != want.SHA256Compact {
				t.Fatalf("模式 %d 宽度 %d 的完整边缘与独立 Python 结果不同：%d", mode, width, count)
			}
			if mode == ModeOutline && rendered.RGBAAt(1498, 1974) != background {
				t.Fatal("重叠区仍然出现原 mask 中不存在的内部边界")
			}
		}
	}
}

func TestSelectedOverlapInstanceHighlightsItsCompleteOriginalOutline(t *testing.T) {
	m, golden := readOverlapSample(t)
	for _, width := range []int{1, 2} {
		rendered := RenderInstances(m, RenderOptions{Mode: ModeBoth, Opacity: 0.4, StrokeWidth: width, MaskVisible: true, SelectedID: 79}, nil)
		var points []byte
		for y := 0; y < m.Height; y++ {
			for x := 0; x < m.Width; x++ {
				if rendered.RGBAAt(x, y) == (color.RGBA{G: 255, B: 255, A: 255}) {
					points = binary.LittleEndian.AppendUint32(points, uint32(x))
					points = binary.LittleEndian.AppendUint32(points, uint32(y))
				}
			}
		}
		want := golden.Instances[78].Outline1
		if width == 2 {
			want = golden.Instances[78].Outline2
		}
		if len(points)/8 != want.Count || fmt.Sprintf("%x", sha256.Sum256(points)) != want.SHA256XY {
			t.Fatalf("选中 79 号实例后完整原始轮廓缺失：描边宽度 %d", width)
		}
		if rendered.RGBAAt(1534, 1895) != (color.RGBA{G: 255, B: 255, A: 255}) {
			t.Fatal("79 号实例被其他实例遮挡的原始边缘没有完整高亮")
		}
	}
}

func TestOverlapFillVisibilityAndColorModes(t *testing.T) {
	m, _ := readOverlapSample(t)
	point := image.Pt(1586, 1854)
	if !slices.Equal(InstanceIDsAt(m, point.X, point.Y), []uint32{79, 97}) {
		t.Fatal("实际重叠像素没有返回全部候选实例")
	}
	for _, colorMode := range []ColorMode{ColorPerInstance, ColorUniform} {
		opts := RenderOptions{Mode: ModeFill, ColorMode: colorMode, Opacity: 1, Seed: 17, MaskVisible: true}
		rendered := RenderInstances(m, opts, nil)
		id := uint32(97)
		if colorMode == ColorUniform {
			id = 1
		}
		if rendered.RGBAAt(point.X, point.Y) != GoldenRatioColor(id, 17) {
			t.Fatal("完整填充没有遵循实例颜色或统一颜色设置")
		}
		opts.Opacity = 0
		transparent := RenderInstances(m, opts, nil)
		if transparent.RGBAAt(point.X, point.Y) != (color.RGBA{R: 20, G: 20, B: 24, A: 255}) {
			t.Fatal("零透明度填充没有保留背景")
		}
	}
	opts := RenderOptions{Mode: ModeBoth, Opacity: 1, MaskVisible: false, SelectedID: 79}
	hidden := RenderInstances(m, opts, nil)
	if hidden.RGBAAt(point.X, point.Y) != (color.RGBA{R: 20, G: 20, B: 24, A: 255}) {
		t.Fatal("隐藏掩码后仍然绘制了填充或选中实例")
	}
}

func TestOverlapHitCyclingHoverAndCanvasTransforms(t *testing.T) {
	app := &ViewerApp{nuiConfig: newNuxtUIConfig(), mode: ModeBoth, opacity: 0.5, zoomScale: 1, maskVisible: true}
	app.loadMask(filepath.Join("testdata", "overlap", "b6_mask.tif"))
	if app.instMap == nil || app.instMap.Width != 3021 || app.instMap.Height != 2942 {
		t.Fatalf("B6 原图没有完整加载：%s", app.statusText)
	}
	export := bytes.Clone(app.renderedRGBA.Pix)
	tester := ui.NewTester(app.view, 1040, 860)
	canvasPoint := func() (float32, float32) {
		return app.canvasViewport.X + app.canvasOffset.X + float32(1586.5*app.zoomScale),
			app.canvasViewport.Y + app.canvasOffset.Y + float32(1854.5*app.zoomScale)
	}
	x, y := canvasPoint()
	initialOrigin := ui.Point{X: app.canvasViewport.X + app.canvasOffset.X, Y: app.canvasViewport.Y + app.canvasOffset.Y}
	initialX, initialY, _ := app.canvasImagePoint(x-app.canvasViewport.X, y-app.canvasViewport.Y)
	for _, want := range []uint32{79, 97} {
		tester.ClickAt(x, y)
		origin := ui.Point{X: app.canvasViewport.X + app.canvasOffset.X, Y: app.canvasViewport.Y + app.canvasOffset.Y}
		imageX, imageY, inside := app.canvasImagePoint(x-app.canvasViewport.X, y-app.canvasViewport.Y)
		if app.selectedID != want || origin != initialOrigin || !inside || imageX != initialX || imageY != initialY {
			t.Fatalf("适应窗口下选择面板改变了原图位置或候选顺序：实例 %d，位置 %+v", app.selectedID, app.canvasOffset)
		}
	}
	app.setZoomAt(1, app.canvasViewport.W/2, app.canvasViewport.H/2)
	app.selectCell(79)
	app.focusSelectedCell()
	tester.Frame()
	app.selectCell(0)
	x, y = canvasPoint()
	tester.Move(x, y)
	if !strings.Contains(app.hoverText, "#79, #97") || !strings.Contains(app.hoverText, "重复单击切换") {
		t.Fatalf("悬停没有说明完整重叠候选：%s", app.hoverText)
	}
	for _, want := range []uint32{79, 97, 79} {
		tester.ClickAt(x, y)
		if app.selectedID != want {
			t.Fatalf("同一重叠位置没有稳定循环选择：%d != %d", app.selectedID, want)
		}
	}
	app.fitWindow()
	tester.Frame()
	x, y = canvasPoint()
	tester.ClickAt(x, y)
	if app.selectedID != 79 {
		t.Fatal("适应窗口后的首次单击没有重新开始候选选择")
	}
	// 在已经适应窗口的同一物理像素重新开始，覆盖原有候选缓存仍然命中的情形。
	if !app.lastPickValid || !slices.Equal(app.lastPickIDs, []uint32{79, 97}) {
		t.Fatal("适应窗口回归缺少真实重叠候选缓存")
	}
	app.fitWindow()
	tester.Frame()
	tester.ClickAt(x, y)
	if app.selectedID != 79 {
		t.Fatal("79 号实例适应窗口后继续使用了之前的候选轮换缓存")
	}
	tester.Press(x, y)
	tester.Move(x+32, y+24)
	tester.Release(x+32, y+24)
	if app.selectedID != 79 {
		t.Fatal("拖动改变了选中的重叠实例")
	}
	x, y = canvasPoint()
	tester.ClickAt(x, y)
	if app.selectedID != 79 {
		t.Fatal("拖动结束后的首次单击没有重新开始候选选择")
	}
	tester.Press(x, y)
	tester.CancelPress()
	tester.ClickAt(x, y)
	if app.selectedID != 79 {
		t.Fatal("取消单击触发了重叠实例轮换")
	}
	if !bytes.Equal(export, app.renderedRGBA.Pix) {
		t.Fatal("界面选中高亮改变了导出图像")
	}
}

func TestSinglePageLabelsKeepStoredDataAndOpaqueCompositing(t *testing.T) {
	m, err := ReadTIFFMask(filepath.Join("testdata", "single-page-mask.tif"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Instances) != 0 {
		t.Fatal("单页标签图不应生成文件中未保存的逐实例原始 mask")
	}
	rendered := RenderInstances(m, RenderOptions{Mode: ModeBoth, Opacity: 0.4, StrokeWidth: 1, MaskVisible: true}, nil)
	for index := 0; index < len(rendered.Pix); index += 4 {
		if rendered.Pix[index+3] != 255 {
			t.Fatal("单页透明度混合没有生成有效的不透明画布")
		}
	}
	for index, id := range m.Labels {
		if id != 0 {
			if !slices.Equal(InstanceIDsAt(m, index%m.Width, index/m.Width), []uint32{id}) {
				t.Fatal("单页像素命中与文件标签不同")
			}
			return
		}
	}
	t.Fatal("真实单页样本缺少前景像素")
}

func TestFullyCoveredInstanceRemainsMeasurableSelectableAndResizable(t *testing.T) {
	m := organoidCanvasMask(t)
	metrics := ComputeCellMetrics(m)
	cell := metrics[58]
	if len(metrics) != 94 || cell == nil || cell.Area != 2400 || math.Abs(cell.CentroidX-1194.2104166666666) > 1e-9 || math.Abs(cell.CentroidY-1389.98625) > 1e-9 {
		t.Fatalf("完全被覆盖的真实 58 号实例没有完整保留：%+v", cell)
	}
	flat := *m
	flat.Instances = nil
	if _, exists := ComputeCellMetrics(&flat)[58]; exists {
		t.Fatal("样本 58 号实例应在兼容标签缓存中完全被覆盖")
	}
	resized, err := maskWithBaseImage(m, organoidBaseImage(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(resized.Instances) != len(m.Instances) || *ComputeCellMetrics(resized)[58] != *cell {
		t.Fatal("完整底图画布改变了被覆盖实例的原始测量")
	}
	app := &ViewerApp{mode: ModeBoth, opacity: 0.5, zoomScale: 1, maskVisible: true}
	app.loadMask(filepath.Join("testdata", "organoid-canvas", "sample_mask.tif"))
	app.selectCell(57)
	app.selectNextCell()
	if app.selectedID != 58 {
		t.Fatal("逐实例浏览跳过了完全被覆盖的对象")
	}
	instance := m.Instances[57]
	found := false
	for y := instance.Y; y < instance.Y+instance.Height && !found; y++ {
		for x := instance.X; x < instance.X+instance.Width; x++ {
			if instance.IsEdge(x, y, 1) {
				if !slices.Contains(InstanceIDsAt(m, x, y), uint32(58)) {
					t.Fatal("完全被覆盖的对象未进入实际像素的候选列表")
				}
				rendered := RenderInstances(m, RenderOptions{Mode: ModeBoth, Opacity: 0.5, StrokeWidth: 1, MaskVisible: true, SelectedID: 58}, nil)
				if rendered.RGBAAt(x, y) != (color.RGBA{G: 255, B: 255, A: 255}) {
					t.Fatal("完全被覆盖的对象没有完整选中轮廓")
				}
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("真实 58 号实例缺少原始轮廓")
	}
}
