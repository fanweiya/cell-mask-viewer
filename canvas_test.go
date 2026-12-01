package main

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func canvasTestApp(t *testing.T) *ViewerApp {
	t.Helper()
	app := &ViewerApp{nuiConfig: newNuxtUIConfig(), mode: ModeBoth, opacity: 1, zoomScale: 0.2, strokeWidth: 1, maskVisible: true}
	path := "C:/算法/AIsoftware2/tests_images/blue_foci/result/A1_13_output_BF_multimasks.tif"
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("未提供真实 TIFF 样本，无法执行画布集成测试")
	} else if err != nil {
		t.Fatal(err)
	}
	app.loadMask(path)
	if app.instMap == nil || len(app.sortedCellIDs) == 0 {
		t.Fatalf("无法读取真实 TIFF 样本：%s", app.statusText)
	}
	return app
}

func canvasPixels(img *image.RGBA) []byte {
	var pixels []byte
	for y := 100; y < 300; y++ {
		start := img.PixOffset(30, y)
		pixels = append(pixels, img.Pix[start:start+600*4]...)
	}
	return pixels
}

func TestCanvasLeftDragMovesSmallImage(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	before := canvasPixels(tester.Image())
	if tester.FramePending() {
		t.Fatal("画布尺寸稳定后不应持续请求重绘")
	}
	tester.Press(200, 180)
	tester.Move(280, 230)
	tester.Release(280, 230)
	if app.selectedID != 0 {
		t.Fatal("拖动画布不应选中细胞")
	}
	if bytes.Equal(before, canvasPixels(tester.Image())) {
		t.Fatal("小图片左键拖动后画布没有移动")
	}
}

func TestSelectionDoesNotAlterExportImage(t *testing.T) {
	app := canvasTestApp(t)
	before := bytes.Clone(app.renderedRGBA.Pix)
	app.selectNextCell()
	if app.selectedID == 0 {
		t.Fatal("下一个细胞没有选中目标")
	}
	if !bytes.Equal(before, app.renderedRGBA.Pix) {
		t.Fatal("界面选中标记不应写入导出图片")
	}
}

func TestCellNavigationExposesSelectedInstance(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	app.selectNextCell()
	tester.Frame()
	label := fmt.Sprintf("图像画布 · 实例 #%d", app.selectedID)
	if _, ok := tester.Access(label); !ok {
		t.Fatalf("画布没有标记当前选中的细胞：%s", label)
	}
}

func TestNavigationCentersAndKeepsSelectionVisible(t *testing.T) {
	for _, size := range [][2]int{{720, 520}, {1040, 860}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			app := canvasTestApp(t)
			tester := ui.NewTester(app.view, size[0], size[1])
			for _, navigate := range []func(){app.selectNextCell, app.selectPrevCell, app.selectPrevCell, app.selectNextCell} {
				navigate()
				tester.Frame()
				r, ok := app.selectionRect()
				if !ok || math.Abs(float64(r.X+r.W/2-app.canvasViewport.W/2)) > 1 || math.Abs(float64(r.Y+r.H/2-app.canvasViewport.H/2)) > 1 {
					t.Fatalf("选中细胞没有居中：%+v，画布 %+v", r, app.canvasViewport)
				}
				tester.Advance(6 * time.Second)
				img := tester.Image()
				x := int(app.canvasViewport.X + r.X + r.W/2)
				y := int(app.canvasViewport.Y + r.Y + 1)
				pixel := img.RGBAAt(x, y)
				if pixel.B < 180 || pixel.R > 80 {
					t.Fatalf("定位边框没有持续绘制：坐标 %d,%d，颜色 %+v", x, y, pixel)
				}
			}
		})
	}
}

func TestCanvasZoomKeepsPointerAnchor(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	x, y := app.canvasViewport.W/3, app.canvasViewport.H/3
	beforeX := float64(x-app.canvasOffset.X) / app.zoomScale
	beforeY := float64(y-app.canvasOffset.Y) / app.zoomScale
	bitmap := app.rendered
	tester.Scroll(app.canvasViewport.X+x, app.canvasViewport.Y+y, 0, -120)
	afterX := float64(x-app.canvasOffset.X) / app.zoomScale
	afterY := float64(y-app.canvasOffset.Y) / app.zoomScale
	if math.Abs(beforeX-afterX) > 0.001 || math.Abs(beforeY-afterY) > 0.001 {
		t.Fatalf("缩放改变了光标对应的图像点：(%f,%f) → (%f,%f)", beforeX, beforeY, afterX, afterY)
	}
	if app.rendered != bitmap {
		t.Fatal("缩放不应重新生成整张图像")
	}
}

func TestCanvasPanCaptureAndCancel(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	start := app.canvasOffset
	tester.Press(200, 180)
	tester.Move(-80, 220)
	tester.Release(-80, 220)
	if app.panning || math.Abs(float64(app.canvasOffset.X-start.X+280)) > 1 {
		t.Fatalf("离开画布后的拖动没有正确结束：%+v", app.canvasOffset)
	}
	tester.Press(200, 180)
	tester.CancelPress()
	if app.panning || app.selectedID != 0 {
		t.Fatal("取消鼠标输入后不应继续拖动或选中细胞")
	}
}

func TestSelectionVisibleWhenMaskHiddenAndScaled(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	tester.SetScale(1.5)
	app.maskVisible = false
	app.refreshRender()
	app.selectNextCell()
	tester.Frame()
	r, ok := app.selectionRect()
	if !ok || r.W < 24 || r.H < 24 {
		t.Fatalf("隐藏掩码或调整 DPI 后没有可辨认的选中框：%+v", r)
	}
	tester.Key(0, ui.KeyEscape)
	if _, visible := app.selectionRect(); visible {
		t.Fatal("Esc 没有清除选中框")
	}
}

func TestFitRestoresImageAfterFreePan(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	tester.Press(200, 180)
	tester.Move(900, 580)
	tester.Release(900, 580)
	app.fitWindow()
	tester.Frame()
	w := float32(float64(app.instMap.Width) * app.zoomScale)
	h := float32(float64(app.instMap.Height) * app.zoomScale)
	if app.canvasOffset.X < 0 || app.canvasOffset.Y < 0 || app.canvasOffset.X+w > app.canvasViewport.W+1 || app.canvasOffset.Y+h > app.canvasViewport.H+1 {
		t.Fatalf("适应窗口没有恢复完整图像：位置 %+v，画布 %+v", app.canvasOffset, app.canvasViewport)
	}
}

func TestCanvasClickSelectsCorrectCellAfterPanAndZoom(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	app.selectNextCell()
	tester.Frame()
	want := app.selectedID
	cell := app.cellMetrics[want]
	app.setZoomAt(1, app.canvasViewport.W/2, app.canvasViewport.H/2)
	app.focusSelectedCell()
	tester.Frame()
	app.selectCell(0)
	tester.Frame()
	for y := cell.MinY + 1; y < cell.MaxY; y++ {
		for x := cell.MinX + 1; x < cell.MaxX; x++ {
			index := y*app.instMap.Width + x
			if app.instMap.Labels[index] != want || app.instMap.Labels[index-1] != want || app.instMap.Labels[index+1] != want || app.instMap.Labels[index-app.instMap.Width] != want || app.instMap.Labels[index+app.instMap.Width] != want {
				continue
			}
			px := app.canvasViewport.X + app.canvasOffset.X + float32(x) + 0.5
			py := app.canvasViewport.Y + app.canvasOffset.Y + float32(y) + 0.5
			tester.ClickAt(px, py)
			if app.selectedID != want {
				t.Fatalf("单击选中了错误实例：得到 %d，预期 %d", app.selectedID, want)
			}
			tester.Key(0, ui.KeyEscape)
			if app.selectedID != 0 {
				t.Fatal("Esc 没有取消单击选中")
			}
			return
		}
	}
	t.Fatal("真实样本中的目标实例没有可测试的内部像素")
}

func TestSelectedMetricsShowBoundingCoordinates(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	app.selectNextCell()
	tester.Frame()
	cm := app.cellMetrics[app.selectedID]
	for _, want := range []string{"左上坐标", "右下坐标", fmt.Sprintf("(%d, %d)", cm.MinX, cm.MinY), fmt.Sprintf("(%d, %d)", cm.MaxX, cm.MaxY)} {
		if !tester.HasText(want) {
			t.Fatalf("测量信息没有显示 %q", want)
		}
	}
}

func TestCanvasMiddleAndSpaceDragDoNotSelect(t *testing.T) {
	app := canvasTestApp(t)
	tester := ui.NewTester(app.view, 1040, 860)
	for _, button := range []int{0, 2} {
		start := app.canvasOffset
		if button == 0 {
			tester.KeyDown(ui.KeySpace)
		}
		tester.PressButton(button, 200, 180)
		tester.Move(240, 210)
		tester.ReleaseButton(button, 240, 210)
		tester.KeyUp(ui.KeySpace)
		if app.selectedID != 0 || app.panning || math.Abs(float64(app.canvasOffset.X-start.X-40)) > 1 {
			t.Fatalf("鼠标按钮 %d 的平移不正确：位置 %+v", button, app.canvasOffset)
		}
	}
}
