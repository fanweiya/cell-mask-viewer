package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBaseVisibilityToolbar(t *testing.T) {
	app := &ViewerApp{nuiConfig: newNuxtUIConfig(), mode: ModeFill, opacity: 1, zoomScale: 1, strokeWidth: 1, maskVisible: true}
	tester := ui.NewTester(app.view, 720, 520)
	if button, ok := tester.Access("无底图"); !ok || !button.Disabled {
		t.Fatal("未加载底图时显隐按钮应停用")
	}
	tester.Key(0, ui.KeyB)
	app.loadMask(filepath.Join("testdata", "overlap", "b6_mask.tif"))
	tester.Frame()
	app.selectCell(79)
	tester.Frame()
	app.setZoomAt(1.25, 160, 120)
	tester.Frame()
	base, offset, zoom := app.baseImage, app.canvasOffset, app.zoomScale
	if base == nil {
		t.Fatal(app.statusText)
	}
	if err := tester.Click("底图显示"); err != nil {
		t.Fatal(err)
	}
	if app.visibleBaseImage() != nil || app.baseImage != base || !app.maskVisible || app.selectedID != 79 || app.canvasOffset != offset || app.zoomScale != zoom {
		t.Fatal("隐藏底图影响了掩码、已加载的图片或当前位置")
	}
	if err := tester.Click("掩码显示"); err != nil {
		t.Fatal(err)
	}
	if app.maskVisible || app.visibleBaseImage() != nil {
		t.Fatal("不能分别关闭两个图层")
	}
	if err := tester.Click("底图隐藏"); err != nil {
		t.Fatal(err)
	}
	if app.maskVisible || app.visibleBaseImage() != base {
		t.Fatal("恢复底图时改变了掩码状态")
	}
	tester.Key(0, ui.KeyM)
	tester.Key(0, ui.KeyB)
	if !app.maskVisible || app.visibleBaseImage() != nil {
		t.Fatal("快捷键未独立控制两个图层")
	}
	app.loadBaseImage(filepath.Join("testdata", "overlap", "labelme", "b6.jpg"))
	if app.visibleBaseImage() == nil || !app.maskVisible {
		t.Fatal("手动更换底图后未显示")
	}
}

func TestBaseVisibilityRenderingAndExport(t *testing.T) {
	m, _ := readOverlapSample(t)
	base, err := OpenWICRegionImage(filepath.Join("testdata", "overlap", "labelme", "b6.jpg"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	m, err = maskWithBaseImage(m, base)
	if err != nil {
		t.Fatal(err)
	}
	region := image.Rect(1500, 1750, 1660, 1910)
	view := ViewportSpec{Width: region.Dx(), Height: region.Dy(), Scale: 1, OffsetX: -float64(region.Min.X), OffsetY: -float64(region.Min.Y)}
	photo, err := base.ReadRegion(region, region.Dx(), region.Dy())
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []*InstanceMap{m, sparseCopy(m)} {
		app := &ViewerApp{instMap: data, baseImage: base, mode: ModeFill, opacity: 1, strokeWidth: 1, maskVisible: true, selectedID: 79}
		app.refreshRender()
		for _, state := range []struct{ photo, masks bool }{{true, true}, {false, true}, {false, false}, {true, false}} {
			_, _, before, _ := base.Stats()
			if state.photo != (app.visibleBaseImage() != nil) {
				app.toggleBaseImage()
			}
			if state.masks != app.maskVisible {
				app.maskVisible = state.masks
				app.refreshRender()
			}
			display, origin := app.renderedRGBA, image.Point{}
			if data.Sparse {
				app.viewportBitmap(view)
				display = app.viewportBase
				origin = image.Pt(int(app.viewportSpec.OffsetX), int(app.viewportSpec.OffsetY))
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, &exportRegion{Image: app.exportImage(), rect: region}); err != nil {
				t.Fatal(err)
			}
			exported, err := png.Decode(&buf)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, after, _ := base.Stats(); !state.photo && after != before {
				t.Fatal("隐藏后仍然读取了底图")
			}
			for y := region.Min.Y; y < region.Max.Y; y++ {
				for x := region.Min.X; x < region.Max.X; x++ {
					p := image.Pt(x, y).Sub(region.Min)
					want := color.RGBA{20, 20, 24, 255}
					if state.photo {
						want = photo.RGBAAt(p.X, p.Y)
					}
					if id := m.LabelAt(x, y); state.masks && id != 0 {
						want = GoldenRatioColor(id, 0)
					}
					if display.RGBAAt(x+origin.X, y+origin.Y) != want || color.RGBAModel.Convert(exported.At(p.X, p.Y)) != want {
						t.Fatalf("显示或导出像素不符，位置 %d,%d，底图 %v，掩码 %v，大图 %v", x, y, state.photo, state.masks, data.Sparse)
					}
				}
			}
		}
	}
}
