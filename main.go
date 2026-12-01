package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

//go:embed icon.png
var appIconPNG []byte

const appVersion = "0.1.7"

// ViewerConfigData stores user preferences across runs
type ViewerConfigData struct {
	LastDir     string  `json:"last_dir"`
	ModeStr     string  `json:"mode_str"`
	Opacity     float64 `json:"opacity"`
	StrokeWidth int     `json:"stroke_width"`
	MaskVisible bool    `json:"mask_visible"`
	ColorSeed   uint32  `json:"color_seed"`
}

// ViewerApp controls the GUI state and rendering pipeline.
type ViewerApp struct {
	win               *mygo.Window
	tray              *mygo.Tray
	nuiConfig         nui.AppConfig
	modeSelect        nui.SelectState[RenderMode]
	maskPath          string
	lastDir           string
	seedHistory       []uint32
	instMap           *InstanceMap
	baseImage         image.Image
	renderedRGBA      *image.RGBA
	rendered          *ui.Bitmap
	placeholderBitmap *ui.Bitmap
	canvasScroll      ui.ScrollState
	mode              RenderMode
	colorMode         ColorMode
	modeStr           string
	opacity           float64
	zoomScale         float64
	colorSeed         uint32
	strokeWidth       int
	maskVisible       bool
	selectedID        uint32
	cellMetrics       map[uint32]*CellMetrics
	sortedCellIDs     []uint32
	statusText        string
	hoverText         string
	quitting          bool

	// Canvas navigation state (V2 anchor zoom, V3 space-drag pan, V6 F1 help).
	spacePan bool
	panning  bool
	panLastX float32
	panLastY float32
	showHelp bool
	dpiScale float64
}

func (app *ViewerApp) buildTrayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			Label:    "CellMaskViewer v" + appVersion,
			Disabled: true,
		},
		mygo.Separator(),
		{
			Label: "显示主窗口",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.win.Show()
				app.win.Focus()
			},
		},
		{
			Label: "隐藏主窗口",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.win.Hide()
			},
		},
		mygo.Separator(),
		{
			Label: "打开文件...",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.win.Show()
				app.win.Focus()
				app.openFileDialog()
			},
		},
		{
			Label: "打乱调色板",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.colorSeed++
				app.refreshRender()
			},
		},
		{
			Label: "切换掩码显隐",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.maskVisible = !app.maskVisible
				app.refreshRender()
			},
		},
		{
			Label: "显示模式",
			Submenu: []*mygo.MenuItem{
				{
					Label: "只显示轮廓",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						app.mode = ModeOutline
						app.modeStr = "只显示轮廓"
						app.refreshRender()
					},
				},
				{
					Label: "半透明填充",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						app.mode = ModeFill
						app.modeStr = "半透明填充"
						app.refreshRender()
					},
				},
				{
					Label: "填充加轮廓",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						app.mode = ModeBoth
						app.modeStr = "填充加轮廓"
						app.refreshRender()
					},
				},
			},
		},
		mygo.Separator(),
		{
			Label: "检查更新...",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				updater.CheckForUpdates()
			},
		},
		mygo.Separator(),
		{
			Label: "退出 CellMaskViewer",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				app.quitting = true
				if app.tray != nil {
					app.tray.Destroy()
				}
				mygo.App.Quit()
			},
		},
	})
}

func (app *ViewerApp) setupTray() {
	t, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "cellmaskviewer-tray",
		Icon:    appIconPNG,
		ToolTip: "CellMaskViewer v" + appVersion + " · 实例掩码查看器",
		Menu:    app.buildTrayMenu(),
	})
	if err != nil {
		panic(err)
	}
	app.tray = t
}

func (app *ViewerApp) selectCell(id uint32) {
	if app.selectedID == id {
		return
	}
	app.selectedID = id
	app.refreshRender()
}

func (app *ViewerApp) selectNextCell() {
	if len(app.sortedCellIDs) == 0 {
		return
	}
	if app.selectedID == 0 {
		app.selectCell(app.sortedCellIDs[0])
		return
	}
	idx, found := slices.BinarySearch(app.sortedCellIDs, app.selectedID)
	if !found {
		app.selectCell(app.sortedCellIDs[0])
		return
	}
	nextIdx := (idx + 1) % len(app.sortedCellIDs)
	app.selectCell(app.sortedCellIDs[nextIdx])
}

func (app *ViewerApp) selectPrevCell() {
	if len(app.sortedCellIDs) == 0 {
		return
	}
	if app.selectedID == 0 {
		app.selectCell(app.sortedCellIDs[len(app.sortedCellIDs)-1])
		return
	}
	idx, found := slices.BinarySearch(app.sortedCellIDs, app.selectedID)
	if !found {
		app.selectCell(app.sortedCellIDs[0])
		return
	}
	prevIdx := (idx - 1 + len(app.sortedCellIDs)) % len(app.sortedCellIDs)
	app.selectCell(app.sortedCellIDs[prevIdx])
}

func (app *ViewerApp) refreshRender() {
	if app.instMap == nil {
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	opts := RenderOptions{
		Mode:        app.mode,
		ColorMode:   app.colorMode,
		Opacity:     app.opacity,
		Seed:        app.colorSeed,
		StrokeWidth: app.strokeWidth,
		MaskVisible: app.maskVisible,
		SelectedID:  app.selectedID,
	}
	rgba := RenderInstances(app.instMap, opts, app.baseImage)
	app.renderedRGBA = rgba

	if app.zoomScale < 0.99 || app.zoomScale > 1.01 {
		sw := int(float64(rgba.Bounds().Dx()) * app.zoomScale)
		sh := int(float64(rgba.Bounds().Dy()) * app.zoomScale)
		scaled := image.NewRGBA(image.Rect(0, 0, sw, sh))
		for y := 0; y < sh; y++ {
			sy := int(float64(y) / app.zoomScale)
			for x := 0; x < sw; x++ {
				sx := int(float64(x) / app.zoomScale)
				scaled.Set(x, y, rgba.At(sx, sy))
			}
		}
		app.rendered = ui.NewBitmap(scaled)
	} else {
		app.rendered = ui.NewBitmap(rgba)
	}

	if app.win != nil {
		app.win.Invalidate()
	}
}

func (app *ViewerApp) loadMask(path string) {
	instMap, err := ReadTIFFMask(path)
	if err != nil {
		app.statusText = fmt.Sprintf("打开失败: %s (%v)", filepath.Base(path), err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	app.maskPath = path
	app.instMap = instMap
	app.cellMetrics = ComputeCellMetrics(app.instMap)
	app.sortedCellIDs = make([]uint32, 0, len(app.cellMetrics))
	for id := range app.cellMetrics {
		app.sortedCellIDs = append(app.sortedCellIDs, id)
	}
	slices.Sort(app.sortedCellIDs)
	app.selectedID = 0

	app.statusText = fmt.Sprintf("文件: %s | 尺寸: %dx%d | 实例总数: %d",
		filepath.Base(path), app.instMap.Width, app.instMap.Height, app.instMap.TotalCells)

	app.baseImage = nil

	app.refreshRender()
	if app.win != nil {
		app.fitWindow()
	}
}

func (app *ViewerApp) zoomIn() {
	app.zoomScale *= 1.25
	if app.zoomScale > 8.0 {
		app.zoomScale = 8.0
	}
	app.refreshRender()
}

func (app *ViewerApp) zoomOut() {
	app.zoomScale /= 1.25
	if app.zoomScale < 0.05 {
		app.zoomScale = 0.05
	}
	app.refreshRender()
}

// watchDPI keeps layout metrics in step with the monitor's scale factor, so
// labels and fixed-width panels do not clip after crossing monitors with
// different DPI (the process already runs PerMonitorV2).
func (app *ViewerApp) watchDPI() {
	if app.win == nil {
		return
	}
	app.dpiScale = mygo.Screen.DisplayMatching(app.win.Bounds()).ScaleFactor
	app.win.OnMove(func() {
		if app.win == nil {
			return
		}
		app.applyDPIScale(mygo.Screen.DisplayMatching(app.win.Bounds()).ScaleFactor)
	})
}

// applyDPIScale re-derives viewport metrics for a new scale factor.
func (app *ViewerApp) applyDPIScale(scale float64) {
	if scale <= 0 || scale == app.dpiScale {
		return
	}
	app.dpiScale = scale
	app.fitWindow()
	app.statusText = fmt.Sprintf("显示缩放已切换至 %.0f%%，已按新 DPI 重新适配视口", scale*100)
	if app.win != nil {
		app.win.Invalidate()
	}
}

// zoomStepAt zooms around the pointer: the image point under the cursor stays
// anchored, instead of every step scaling from the view's top-left corner.
func (app *ViewerApp) zoomStepAt(cursorX, cursorY float32, zoomInDirection bool) {
	oldScale := app.zoomScale
	if zoomInDirection {
		app.zoomIn()
	} else {
		app.zoomOut()
	}
	if oldScale <= 0 || app.zoomScale <= 0 || oldScale == app.zoomScale {
		return
	}
	ratio := float32(app.zoomScale / oldScale)
	nx := (app.canvasScroll.X+cursorX)*ratio - cursorX
	ny := (app.canvasScroll.Y+cursorY)*ratio - cursorY
	if nx < 0 {
		nx = 0
	}
	if ny < 0 {
		ny = 0
	}
	app.canvasScroll.X = nx
	app.canvasScroll.Y = ny
}

func generateCellPlaceholderBitmap() *ui.Bitmap {
	w, h := 280, 180
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))

	bg := color.RGBA{R: 246, G: 249, B: 253, A: 255}
	cardBorder := color.RGBA{R: 215, G: 228, B: 242, A: 255}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x == 0 || x == w-1 || y == 0 || y == h-1 {
				rgba.Set(x, y, cardBorder)
			} else {
				rgba.Set(x, y, bg)
			}
		}
	}

	// Draw subtle microscope circular field grid (dashed circle)
	cx, cy := w/2, h/2-6
	r := 68
	dishBorder := color.RGBA{R: 200, G: 215, B: 235, A: 255}
	for deg := 0; deg < 360; deg += 3 {
		if (deg/12)%2 == 0 {
			rad := float64(deg) * math.Pi / 180.0
			px := cx + int(float64(r)*math.Cos(rad))
			py := cy + int(float64(r)*math.Sin(rad))
			if px >= 0 && px < w && py >= 0 && py < h {
				rgba.Set(px, py, dishBorder)
			}
		}
	}

	// Helper to draw an ellipse cell with nucleus
	drawCell := func(ox, oy, rx, ry int, angle float64, fill, border, nucleus color.RGBA) {
		cosA := math.Cos(angle)
		sinA := math.Sin(angle)
		for y := -ry - 2; y <= ry+2; y++ {
			for x := -rx - 2; x <= rx+2; x++ {
				xr := float64(x)*cosA + float64(y)*sinA
				yr := -float64(x)*sinA + float64(y)*cosA
				d := (xr*xr)/float64(rx*rx) + (yr*yr)/float64(ry*ry)
				px := ox + x
				py := oy + y
				if px < 0 || px >= w || py < 0 || py >= h {
					continue
				}
				if d <= 1.0 {
					if d >= 0.75 {
						rgba.Set(px, py, border)
					} else {
						rgba.Set(px, py, fill)
					}
				}
			}
		}
		// Nucleus in center
		nr := 4
		for ny := -nr; ny <= nr; ny++ {
			for nx := -nr; nx <= nr; nx++ {
				if nx*nx+ny*ny <= nr*nr {
					px := ox + nx
					py := oy + ny
					if px >= 0 && px < w && py >= 0 && py < h {
						rgba.Set(px, py, nucleus)
					}
				}
			}
		}
	}

	// Draw 5 stylized cells with instance segmentation colors
	// 1. Turquoise / Teal Cell
	drawCell(cx-34, cy-22, 22, 16, 0.3,
		color.RGBA{R: 190, G: 242, B: 235, A: 255},
		color.RGBA{R: 20, G: 165, B: 150, A: 255},
		color.RGBA{R: 10, G: 110, B: 100, A: 255})

	// 2. Violet / Purple Cell
	drawCell(cx+28, cy-20, 20, 18, -0.4,
		color.RGBA{R: 230, G: 220, B: 255, A: 255},
		color.RGBA{R: 120, G: 80, B: 230, A: 255},
		color.RGBA{R: 70, G: 35, B: 170, A: 255})

	// 3. Amber / Golden Cell (Selected instance with bounding box)
	selX, selY, selRx, selRy := cx-8, cy+22, 24, 18
	drawCell(selX, selY, selRx, selRy, 0.1,
		color.RGBA{R: 255, G: 238, B: 200, A: 255},
		color.RGBA{R: 240, G: 150, B: 20, A: 255},
		color.RGBA{R: 180, G: 90, B: 10, A: 255})

	// 4. Emerald Green Cell
	drawCell(cx+36, cy+26, 18, 14, 0.5,
		color.RGBA{R: 215, G: 248, B: 220, A: 255},
		color.RGBA{R: 35, G: 175, B: 85, A: 255},
		color.RGBA{R: 20, G: 115, B: 55, A: 255})

	// 5. Sky Blue Cell
	drawCell(cx-46, cy+18, 17, 13, -0.2,
		color.RGBA{R: 215, G: 235, B: 255, A: 255},
		color.RGBA{R: 45, G: 135, B: 245, A: 255},
		color.RGBA{R: 25, G: 85, B: 180, A: 255})

	// Bounding Box around the Amber selected cell (Instance detection bounding box)
	bx0, by0 := selX-selRx-4, selY-selRy-4
	bx1, by1 := selX+selRx+4, selY+selRy+4
	boxCol := color.RGBA{R: 230, G: 140, B: 10, A: 255}
	for x := bx0; x <= bx1; x++ {
		if (x/3)%2 == 0 {
			rgba.Set(x, by0, boxCol)
			rgba.Set(x, by1, boxCol)
		}
	}
	for y := by0; y <= by1; y++ {
		if (y/3)%2 == 0 {
			rgba.Set(bx0, y, boxCol)
			rgba.Set(bx1, y, boxCol)
		}
	}
	// Corner handles on bounding box
	for _, pt := range [][2]int{{bx0, by0}, {bx1, by0}, {bx0, by1}, {bx1, by1}} {
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				rgba.Set(pt[0]+dx, pt[1]+dy, boxCol)
			}
		}
	}

	return ui.NewBitmap(rgba)
}

func (app *ViewerApp) openFileDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "选择掩码 TIFF 文件或底图",
		DefaultPath: app.lastDir,
		Filters: []mygo.FileFilter{
			{Name: "Supported Images", Extensions: []string{"tif", "tiff", "jpg", "jpeg", "png"}},
		},
	})
	if err != nil {
		app.statusText = fmt.Sprintf("打开文件对话框失败: %v", err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	app.handlePath(paths[0])
}

func (app *ViewerApp) openBaseImageDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "选择底层明场底图",
		DefaultPath: app.lastDir,
		Filters: []mygo.FileFilter{
			{Name: "Images", Extensions: []string{"jpg", "jpeg", "png", "bmp", "tif", "tiff"}},
		},
	})
	if err != nil {
		app.statusText = fmt.Sprintf("打开底图对话框失败: %v", err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	path := paths[0]
	f, err := os.Open(longPath(path))
	if err != nil {
		app.statusText = fmt.Sprintf("打开底图失败: %v", err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		app.statusText = fmt.Sprintf("解码底图失败: %v", err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	app.baseImage = img
	app.refreshRender()
	if app.win != nil {
		app.win.Invalidate()
	}
}

func (app *ViewerApp) exportPNG() {
	if app.renderedRGBA == nil {
		app.statusText = "当前无渲染结果可导出"
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	defaultName := "mask_rendered.png"
	defaultDir := app.lastDir
	if app.maskPath != "" {
		base := strings.TrimSuffix(filepath.Base(app.maskPath), filepath.Ext(app.maskPath))
		defaultName = base + "_rendered.png"
		defaultDir = filepath.Dir(app.maskPath)
	}
	defaultPath := filepath.Join(defaultDir, defaultName)

	savePath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出渲染图为 PNG",
		DefaultPath: defaultPath,
		Filters: []mygo.FileFilter{
			{Name: "PNG Image", Extensions: []string{"png"}},
		},
	})
	if err != nil || savePath == "" {
		return
	}
	if !strings.HasSuffix(strings.ToLower(savePath), ".png") {
		savePath += ".png"
	}

	outFile, err := os.Create(savePath)
	if err != nil {
		app.statusText = fmt.Sprintf("创建导出文件失败: %v", err)
		if app.win != nil {
			app.win.Invalidate()
		}
		return
	}
	defer outFile.Close()

	if err := png.Encode(outFile, app.renderedRGBA); err != nil {
		app.statusText = fmt.Sprintf("保存 PNG 失败: %v", err)
	} else {
		app.statusText = fmt.Sprintf("已成功导出图像: %s", filepath.Base(savePath))
	}
	if app.win != nil {
		app.win.Invalidate()
	}
}

func getAppConfigPath() string {
	appData := os.Getenv("APPDATA")
	if appData != "" {
		d := filepath.Join(appData, "CellMaskViewer")
		_ = os.MkdirAll(d, 0755)
		return filepath.Join(d, "config.json")
	}
	return "config.json"
}

func (app *ViewerApp) saveConfig() {
	data := ViewerConfigData{
		LastDir:     app.lastDir,
		ModeStr:     app.modeStr,
		Opacity:     app.opacity,
		StrokeWidth: app.strokeWidth,
		MaskVisible: app.maskVisible,
		ColorSeed:   app.colorSeed,
	}
	bytes, err := json.MarshalIndent(data, "", "  ")
	if err == nil {
		_ = os.WriteFile(getAppConfigPath(), bytes, 0644)
	}
}

func (app *ViewerApp) loadConfig() {
	bytes, err := os.ReadFile(getAppConfigPath())
	if err != nil {
		return
	}
	data := ViewerConfigData{MaskVisible: app.maskVisible}
	if err := json.Unmarshal(bytes, &data); err != nil {
		return
	}
	if data.LastDir != "" {
		app.lastDir = data.LastDir
	}
	if data.ModeStr != "" {
		app.modeStr = data.ModeStr
		switch app.modeStr {
		case "半透明填充":
			app.mode = ModeFill
		case "只显示轮廓":
			app.mode = ModeOutline
		default:
			app.mode = ModeBoth
		}
	}
	if data.Opacity > 0 {
		app.opacity = data.Opacity
	}
	if data.StrokeWidth > 0 {
		app.strokeWidth = data.StrokeWidth
	}
	app.maskVisible = data.MaskVisible
	if data.ColorSeed > 0 {
		app.colorSeed = data.ColorSeed
	}
}

func (app *ViewerApp) handlePath(path string) {
	app.lastDir = filepath.Dir(path)
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".tif" || ext == ".tiff" {
		app.loadMask(path)
	} else if ext == ".jpg" || ext == ".jpeg" || ext == ".png" {
		f, err := os.Open(longPath(path))
		if err != nil {
			app.statusText = fmt.Sprintf("打开底图失败: %v", err)
			if app.win != nil {
				app.win.Invalidate()
			}
			return
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			app.statusText = fmt.Sprintf("解码底图失败: %v", err)
			if app.win != nil {
				app.win.Invalidate()
			}
			return
		}
		app.baseImage = img
		app.refreshRender()
	} else {
		app.statusText = fmt.Sprintf("不支持的文件格式: %s", filepath.Base(path))
		if app.win != nil {
			app.win.Invalidate()
		}
	}
}

func (app *ViewerApp) fitWindow() {
	if app.instMap == nil || app.win == nil {
		return
	}
	winW, winH := app.win.Size()
	availW := float64(winW - 32)
	availH := float64(winH - 130)
	if availW <= 0 || availH <= 0 {
		return
	}
	scaleX := availW / float64(app.instMap.Width)
	scaleY := availH / float64(app.instMap.Height)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	if scale > 1.0 {
		scale = 1.0
	}
	app.zoomScale = scale
	app.refreshRender()
}

func (app *ViewerApp) view(c *ui.Context) {
	theme := nui.App(c, app.nuiConfig)
	ui.Column(c).Fill().Children(func() {
		// 全局快捷键在未加载图片时也可使用。
		if c.Shortcut(0, ui.KeyF1) && !c.ShortcutRepeated() {
			app.showHelp = true
		}
		if c.Shortcut(ui.Ctrl, ui.KeyO) {
			app.openFileDialog()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyE) {
			app.exportPNG()
		}
		if c.Shortcut(ui.Ctrl, ui.Key0) {
			app.fitWindow()
		}
		if c.Shortcut(0, ui.KeyM) && !c.ShortcutRepeated() {
			app.maskVisible = !app.maskVisible
			app.refreshRender()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyZ) {
			if len(app.seedHistory) > 0 {
				app.colorSeed = app.seedHistory[len(app.seedHistory)-1]
				app.seedHistory = app.seedHistory[:len(app.seedHistory)-1]
				app.refreshRender()
			}
		}
		if c.Shortcut(0, ui.KeyR) && !c.ShortcutRepeated() {
			app.seedHistory = append(app.seedHistory, app.colorSeed)
			app.colorSeed++
			app.refreshRender()
		}
		if c.Shortcut(0, ui.KeyEscape) {
			if app.selectedID > 0 {
				app.selectCell(0)
			}
		}

		// 工具栏按功能顺序排列，并在窄窗口时显示溢出菜单
		ui.Toolbar(c, func() {
			app.toolbarButton(c, theme, "open", "打开", "打开图像或掩码文件", lucide.FolderOpen(), func() {
				app.openFileDialog()
			}, nui.ButtonOptions{Variant: nui.Solid}, "CmdOrCtrl", "O")
			app.toolbarButton(c, theme, "export", "导出", "导出当前视图为 PNG", lucide.FileDown(), func() {
				app.exportPNG()
			}, nui.ButtonOptions{}, "CmdOrCtrl", "E")
			app.toolbarButton(c, theme, "base", "底图", "选择底层明场图像作为背景", lucide.ImagePlus(), func() {
				app.openBaseImageDialog()
			}, nui.ButtonOptions{})

			nui.Separator(c.Key("toolbar-separator-one"), theme, nui.SeparatorOptions{Vertical: true, Size: nui.XS})

			modeControl := nui.Select(c.Key("display-mode"), theme, &app.mode, &app.modeSelect, nui.SelectOptions{
				Size:        nui.SM,
				Variant:     nui.Subtle,
				Placeholder: "显示模式",
				Leading:     lucide.Scan(),
				OnChange: func() {
					app.modeStr = modeLabel(app.mode)
					app.refreshRender()
				},
			}).Width(132)
			nui.Tooltip(c.Key("display-mode-tooltip"), theme, modeControl, "切换掩码显示模式", nui.TooltipOptions{})

			app.toolbarButton(c, theme, "zoom-in", "放大", "放大视图", lucide.ZoomIn(), func() {
				app.zoomIn()
			}, nui.ButtonOptions{}, "=")
			app.toolbarButton(c, theme, "zoom-out", "缩小", "缩小视图", lucide.ZoomOut(), func() {
				app.zoomOut()
			}, nui.ButtonOptions{}, "-")
			app.toolbarButton(c, theme, "fit", "适应窗口", "缩放适应窗口", lucide.Maximize(), func() {
				app.fitWindow()
			}, nui.ButtonOptions{}, "CmdOrCtrl", "0")

			nui.Separator(c.Key("toolbar-separator-two"), theme, nui.SeparatorOptions{Vertical: true, Size: nui.XS})

			maskLabel := "掩码显示"
			maskIcon := lucide.Eye()
			if !app.maskVisible {
				maskLabel = "掩码隐藏"
				maskIcon = lucide.EyeOff()
			}
			app.toolbarButton(c, theme, "mask", maskLabel, "切换掩码可见性", maskIcon, func() {
				app.maskVisible = !app.maskVisible
				app.refreshRender()
			}, nui.ButtonOptions{Active: app.maskVisible, ActiveColor: nui.Success}, "M")

			app.toolbarButton(c, theme, "zoom-100", "100%", "100% 原始比例", lucide.Scan(), func() {
				app.zoomScale = 1.0
				app.refreshRender()
			}, nui.ButtonOptions{}, "1")
			app.toolbarButton(c, theme, "zoom-50", "50%", "50% 比例缩放", lucide.Scan(), func() {
				app.zoomScale = 0.5
				app.refreshRender()
			}, nui.ButtonOptions{})

			app.toolbarButton(c, theme, "prev-cell", "上一个", "定位至上一个细胞", lucide.ChevronLeft(), func() {
				app.selectPrevCell()
			}, nui.ButtonOptions{})
			app.toolbarButton(c, theme, "next-cell", "下一个", "定位至下一个细胞", lucide.ChevronRight(), func() {
				app.selectNextCell()
			}, nui.ButtonOptions{})

			nui.Separator(c.Key("toolbar-separator-three"), theme, nui.SeparatorOptions{Vertical: true, Size: nui.XS})

			colorLabel := "配色随机"
			if app.colorMode == ColorUniform {
				colorLabel = "配色统一"
			}
			app.toolbarButton(c, theme, "color-mode", colorLabel, "切换实例配色方式", lucide.Palette(), func() {
				if app.colorMode == ColorPerInstance {
					app.colorMode = ColorUniform
				} else {
					app.colorMode = ColorPerInstance
				}
				app.refreshRender()
			}, nui.ButtonOptions{Active: app.colorMode == ColorUniform})

			app.toolbarButton(c, theme, "shuffle", "打乱配色", "随机重新着色", lucide.Shuffle(), func() {
				app.seedHistory = append(app.seedHistory, app.colorSeed)
				app.colorSeed++
				app.refreshRender()
			}, nui.ButtonOptions{}, "R")

			strokeLabel := fmt.Sprintf("描边: %dpx", app.strokeWidth)
			app.toolbarButton(c, theme, "stroke", strokeLabel, "切换轮廓描边粗细", lucide.SquareDashedMousePointer(), func() {
				if app.strokeWidth == 1 {
					app.strokeWidth = 2
				} else {
					app.strokeWidth = 1
				}
				app.refreshRender()
			}, nui.ButtonOptions{Active: app.strokeWidth == 2})

			opLabel := fmt.Sprintf("透明度: %d%%", int(app.opacity*100))
			app.toolbarButton(c, theme, "opacity", opLabel, "点击循环切换透明度", lucide.Palette(), func() {
				if app.opacity < 0.4 {
					app.opacity = 0.5
				} else if app.opacity < 0.65 {
					app.opacity = 0.8
				} else if app.opacity < 0.95 {
					app.opacity = 1.0
				} else {
					app.opacity = 0.3
				}
				app.refreshRender()
			}, nui.ButtonOptions{Active: app.opacity < 1})

			if app.selectedID > 0 {
				app.toolbarButton(c, theme, "clear-selection", "取消选中", "取消当前高亮细胞", lucide.EyeOff(), func() {
					app.selectCell(0)
				}, nui.ButtonOptions{}, "Escape")
			}

			app.toolbarButton(c, theme, "update", "检查更新", "检查最新版本更新", lucide.RefreshCw(), func() {
				updater.CheckForUpdates()
			}, nui.ButtonOptions{})

			helpButton := nui.Button(c.Key("help"), theme, "帮助", nui.ButtonOptions{
				Size:    nui.SM,
				Variant: nui.Soft,
				Color:   nui.Primary,
				Leading: lucide.BookOpen(),
			})
			helpButton.OnClick(func() { app.showHelp = true })
			nui.Tooltip(c.Key("help-tooltip"), theme, helpButton, "查看快捷键与操作说明", nui.TooltipOptions{Kbds: []string{"F1"}})
		}).Padding(4, 10)

		ui.Divider(c)

		// Viewport area
		if app.rendered != nil {
			ui.ScrollBoth(c).TrackScroll(&app.canvasScroll).Grow(1).HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputScroll {
					if ev.DY < 0 {
						app.zoomStepAt(ev.X, ev.Y, true)
						return true
					} else if ev.DY > 0 {
						app.zoomStepAt(ev.X, ev.Y, false)
						return true
					}
				}
				if ev.Kind == ui.InputZoom {
					if ev.Scale > 1.0 {
						app.zoomIn()
						return true
					} else if ev.Scale < 1.0 {
						app.zoomOut()
						return true
					}
				}
				if ev.Kind == ui.InputKeyUp {
					if ev.Key == ui.KeySpace {
						app.spacePan = false
						return true
					}
				}
				if ev.Kind == ui.InputKeyDown {
					switch ev.Key {
					case ui.KeySpace:
						app.spacePan = true
						return true
					case ui.KeyF1:
						app.showHelp = true
						return true
					case ui.KeyEqual:
						app.zoomIn()
						return true
					case ui.KeyMinus:
						app.zoomOut()
						return true
					case ui.Key0:
						app.fitWindow()
						return true
					case ui.Key1:
						app.zoomScale = 1.0
						app.refreshRender()
						return true
					case ui.KeyW, ui.KeyUp:
						app.canvasScroll.Y -= 64
						if app.canvasScroll.Y < 0 {
							app.canvasScroll.Y = 0
						}
						return true
					case ui.KeyS, ui.KeyDown:
						app.canvasScroll.Y += 64
						return true
					case ui.KeyA, ui.KeyLeft:
						app.canvasScroll.X -= 64
						if app.canvasScroll.X < 0 {
							app.canvasScroll.X = 0
						}
						return true
					case ui.KeyD, ui.KeyRight:
						app.canvasScroll.X += 64
						return true
					}
				}
				if app.spacePan {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						app.panning = true
						app.panLastX = ev.X
						app.panLastY = ev.Y
						return true
					}
					if ev.Kind == ui.InputPointerMove && app.panning {
						dx := ev.X - app.panLastX
						dy := ev.Y - app.panLastY
						app.panLastX = ev.X
						app.panLastY = ev.Y
						nx := app.canvasScroll.X - dx
						ny := app.canvasScroll.Y - dy
						if nx < 0 {
							nx = 0
						}
						if ny < 0 {
							ny = 0
						}
						app.canvasScroll.X = nx
						app.canvasScroll.Y = ny
						return true
					}
					if ev.Kind == ui.InputPointerUp {
						app.panning = false
					}
				}
				return false
			}).Children(func() {
				imgElem := ui.Image(c, app.rendered).Cursor(ui.CursorCrosshair).HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputScroll {
						if ev.DY < 0 {
							app.zoomIn()
							return true
						} else if ev.DY > 0 {
							app.zoomOut()
							return true
						}
					}
					return false
				})
				if px, py, over := imgElem.PointerPosition(); over && app.instMap != nil {
					origX := int(float64(px) / app.zoomScale)
					origY := int(float64(py) / app.zoomScale)
					if origX >= 0 && origX < app.instMap.Width && origY >= 0 && origY < app.instMap.Height {
						hoverID := app.instMap.Labels[origY*app.instMap.Width+origX]
						if hoverID > 0 {
							app.hoverText = fmt.Sprintf("坐标: (%d, %d) | 悬停实例: #%d", origX, origY, hoverID)
						} else {
							app.hoverText = fmt.Sprintf("坐标: (%d, %d) | 背景", origX, origY)
						}
					}
					if imgElem.Clicked() {
						if origX >= 0 && origX < app.instMap.Width && origY >= 0 && origY < app.instMap.Height {
							clickedID := app.instMap.Labels[origY*app.instMap.Width+origX]
							app.selectCell(clickedID)
						}
					}
				}
			})
		} else {
			ui.Column(c).Grow(1).Center().Gap(10).Padding(16, 16).Children(func() {
				if app.placeholderBitmap != nil {
					ui.Image(c, app.placeholderBitmap)
				}
				ui.Text(c, "TIFF 图像与细胞实例掩码查看器").FontSize(18).Bold().TextAlign(ui.Center)
				ui.Text(c, "专为生物显微扫描、多实例细胞分割与明场底图配准复核设计").FontSize(12).TextColor(ui.RGB(130, 145, 165)).TextAlign(ui.Center)

				if ui.Button(c, "📂 打开 TIFF 掩码文件...").Clicked() {
					app.openFileDialog()
				}

				ui.Text(c, "支持格式: 单页大图矩阵 · 多页局部包围盒裁剪掩码").FontSize(11).TextColor(ui.RGB(150, 165, 185)).TextAlign(ui.Center)
				ui.Text(c, "交互提示: 直接拖拽 .tif 文件到窗口 | 滚轮连续缩放 | WASD/方向键平移 | 点击细胞读取形心与面积").FontSize(11).TextColor(ui.RGB(160, 175, 195)).TextAlign(ui.Center)
			})
		}

		// 底部状态栏展示测量结果、悬停信息与文件状态
		ui.Divider(c)
		ui.Row(c).Wrap().Padding(6, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			if app.selectedID > 0 {
				if cm, ok := app.cellMetrics[app.selectedID]; ok {
					bw := cm.MaxX - cm.MinX + 1
					bh := cm.MaxY - cm.MinY + 1
					description := fmt.Sprintf("面积 %d px | 尺寸 %d×%d px | 范围 [%d,%d - %d,%d] | 形心 (%.1f, %.1f)",
						cm.Area, bw, bh, cm.MinX, cm.MinY, cm.MaxX, cm.MaxY, cm.CentroidX, cm.CentroidY)
					nui.Alert(c.Key("selected-metrics"), theme, nui.AlertOptions{
						Title:       fmt.Sprintf("实例 #%d", cm.ID),
						Description: description,
						Color:       nui.Primary,
						Variant:     nui.Subtle,
						Icon:        lucide.Scan(),
						Orientation: nui.Set(nui.Horizontal),
					})
				}
			} else {
				nui.Badge(c.Key("selection-tip"), theme, "点击细胞读取测量参数", nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle})
			}

			nui.Badge(c.Key("zoom-status"), theme, fmt.Sprintf("缩放 %.0f%%", app.zoomScale*100), nui.BadgeOptions{Color: nui.Info, Variant: nui.Subtle})
			maskStatus := "掩码显示"
			maskColor := nui.Success
			if !app.maskVisible {
				maskStatus = "掩码隐藏"
				maskColor = nui.Neutral
			}
			nui.Badge(c.Key("mask-status"), theme, maskStatus, nui.BadgeOptions{Color: maskColor, Variant: nui.Subtle})

			if app.hoverText != "" {
				nui.Badge(c.Key("hover-status"), theme, app.hoverText, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft})
			}

			if app.statusText != "" {
				nui.Alert(c.Key("status-message"), theme, nui.AlertOptions{
					Title:       "状态",
					Description: app.statusText,
					Color:       statusColor(app.statusText),
					Variant:     nui.Subtle,
					Icon:        lucide.Info(),
					Orientation: nui.Set(nui.Horizontal),
					Actions: func() {
						copyButton := nui.Button(c.Key("copy-status"), theme, "复制状态", nui.ButtonOptions{
							Size:    nui.XS,
							Variant: nui.Ghost,
							Color:   nui.Neutral,
							Leading: lucide.Copy(),
						})
						copyButton.OnClick(func() {
							_ = mygo.Clipboard.Write(transfer.TextData(app.statusText))
						})
						nui.Tooltip(c.Key("copy-status-tooltip"), theme, copyButton, "复制状态文本", nui.TooltipOptions{})
					},
				})
			}

			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "滚轮缩放").FontSize(11).TextColor(ui.RGB(150, 165, 185))
				nui.Kbd(c.Key("kbd-space"), theme, []string{"Space"}, nui.KbdOptions{Size: nui.XS, Variant: nui.Subtle})
				ui.Text(c, "拖拽平移").FontSize(11).TextColor(ui.RGB(150, 165, 185))
				nui.Kbd(c.Key("kbd-zero"), theme, []string{"0"}, nui.KbdOptions{Size: nui.XS, Variant: nui.Subtle})
				ui.Text(c, "适应窗口").FontSize(11).TextColor(ui.RGB(150, 165, 185))
				nui.Kbd(c.Key("kbd-f1"), theme, []string{"F1"}, nui.KbdOptions{Size: nui.XS, Variant: nui.Subtle})
				ui.Text(c, "帮助").FontSize(11).TextColor(ui.RGB(150, 165, 185))
			})
		})

		nui.ModalWithOptions(c.Key("help-modal"), theme, &app.showHelp, nui.ModalOptions{
			Title:       "快捷键与操作说明",
			Description: "画布浏览、实例选择与渲染控制",
			Width:       nui.Set(float32(520)),
			CloseLabel:  "关闭",
			Footer: func(footerCtx *ui.Context, inner nui.Theme) {
				closeButton := nui.Button(footerCtx.Key("close-help"), inner, "关闭", nui.ButtonOptions{
					Variant: nui.Solid,
					Color:   nui.Primary,
				})
				closeButton.OnClick(func() { app.showHelp = false })
			},
		}, func(inner nui.Theme) {
			if c.Shortcut(0, ui.KeyF1) && !c.ShortcutRepeated() {
				app.showHelp = false
			}
			app.renderShortcutHelp(c, inner)
		})
	})
}

// 按 F1 打开的快捷键与操作说明面板
func (app *ViewerApp) renderShortcutHelp(c *ui.Context, theme nui.Theme) {
	nui.Container(c.Key("help-content"), theme, nui.ContainerOptions{MaxWidth: nui.Set(float32(480))}, func() {
		nui.Alert(c.Key("help-intro"), theme, nui.AlertOptions{
			Title:       "操作提示",
			Description: "滚轮以光标为中心缩放，空格拖拽平移，点击细胞读取形心与面积。",
			Color:       nui.Info,
			Variant:     nui.Subtle,
			Icon:        lucide.Info(),
			Orientation: nui.Set(nui.Horizontal),
		})
		nui.Separator(c.Key("help-separator"), theme, nui.SeparatorOptions{Label: "画布操作"})

		rows := []struct {
			label  string
			keys   []string
			detail string
		}{
			{"光标缩放", []string{"Wheel"}, "滚轮连续缩放，光标下的图像点保持不动"},
			{"放大缩小", []string{"=", "-"}, "键盘与滚轮效果一致"},
			{"适应窗口", []string{"0"}, "自动缩放至当前视口"},
			{"原始比例", []string{"1"}, "恢复 100% 比例"},
			{"平移画布", []string{"WASD", "Arrow"}, "方向键每次移动 64 像素"},
			{"自由平移", []string{"Space"}, "按住空格后拖拽画布"},
			{"撤销配色", []string{"CmdOrCtrl", "Z"}, "回到上一次配色种子"},
			{"打乱配色", []string{"R"}, "随机重新着色"},
			{"掩码显隐", []string{"M"}, "切换掩码显示状态"},
			{"取消选中", []string{"Escape"}, "清除当前高亮细胞"},
			{"打开文件", []string{"CmdOrCtrl", "O"}, "打开掩码 TIFF 或底图"},
			{"导出图像", []string{"CmdOrCtrl", "E"}, "导出当前渲染结果为 PNG"},
			{"帮助面板", []string{"F1"}, "打开或关闭本面板"},
		}
		for i, row := range rows {
			ui.Row(c.Key(fmt.Sprintf("help-row-%d", i))).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, row.label).FontSize(12).TextColor(theme.Text)
				for keyIndex, key := range row.keys {
					nui.Kbd(c.Key(fmt.Sprintf("help-key-%d-%d", i, keyIndex)), theme, []string{key}, nui.KbdOptions{Size: nui.SM})
				}
				ui.Text(c, row.detail).FontSize(11).TextColor(theme.Muted)
			})
		}
	})
}

func main() {
	app := &ViewerApp{
		nuiConfig:   newNuxtUIConfig(),
		mode:        ModeBoth,
		colorMode:   ColorPerInstance,
		modeStr:     "填充加轮廓",
		opacity:     1.0,
		zoomScale:   1.0,
		colorSeed:   0,
		strokeWidth: 1,
		maskVisible: true,
		selectedID:  0,
		statusText:  "就绪：支持直接拖拽 .tif 文件到窗口",
		hoverText:   "",
	}
	app.placeholderBitmap = generateCellPlaceholderBitmap()
	app.modeSelect.SetOptions([]nui.Option[RenderMode]{
		{Value: ModeBoth, Label: "填充加轮廓"},
		{Value: ModeFill, Label: "半透明填充"},
		{Value: ModeOutline, Label: "只显示轮廓"},
	})
	app.loadConfig()

	// Handle initial command line argument if supplied
	if len(os.Args) > 1 {
		app.maskPath = os.Args[1]
	}

	useMirroredUpdates()
	mygo.Use(updater.New(updater.Options{
		Icon:     appIconPNG,
		Language: "zh-Hans",
	}))

	mygo.App.SetName("CellMaskViewer")
	mygo.App.SetLanguages(nui.SupportedLocales()...)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if app.win != nil {
			app.win.Show()
			app.win.Focus()
			if len(args) > 0 {
				app.handlePath(args[0])
			}
		}
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
		app.saveConfig()
	})
	mygo.App.WhenReady(func() {
		mygo.App.SetLocale("zh-Hans")
		initW := 1280
		initH := 860
		disp := mygo.Screen.PrimaryDisplay()
		if wa := disp.WorkArea; wa.Width > 0 && wa.Height > 0 {
			if initW > wa.Width-40 {
				initW = wa.Width - 40
			}
			if initH > wa.Height-60 {
				initH = wa.Height - 60
			}
			if initW < 720 {
				initW = wa.Width
			}
			if initH < 520 {
				initH = wa.Height
			}
		}

		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "AIsoftware2 TIFF 实例掩码查看器",
			Width:     initW,
			Height:    initH,
			MinWidth:  720,
			MinHeight: 520,
			Content:   ui.View(app.view),
		})
		_ = app.win.SetIcon(appIconPNG)
		app.watchDPI()
		app.win.Center()

		app.setupTray()

		hasNotifiedTray := false
		app.win.OnClose(func(e *mygo.CloseEvent) {
			if !app.quitting {
				e.PreventDefault()
				app.win.Hide()
				if !hasNotifiedTray {
					hasNotifiedTray = true
					_ = mygo.NewNotification(mygo.NotificationOptions{
						Title: "CellMaskViewer 已转入后台",
						Body:  "程序已最小化至系统托盘继续运行。如需彻底退出，请右键托盘图标选择退出。",
					}).Show()
				}
			}
		})

		// Register drag and drop callback
		app.win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				app.handlePath(e.Paths[0])
			}
		})

		if app.maskPath != "" {
			app.loadMask(app.maskPath)
		}
	})

	mygo.App.OnWindowAllClosed(func() {})

	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}
