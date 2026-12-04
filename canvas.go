package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (app *ViewerApp) invalidateCanvas() {
	if app.win != nil {
		app.win.Invalidate()
	}
}

func (app *ViewerApp) setZoomAt(scale float64, x, y float32) {
	if app.zoomScale <= 0 {
		return
	}
	minimum := 0.05
	if app.instMap != nil {
		minimum = min(minimum, min(float64(max(1, app.canvasViewport.W-32))/float64(app.instMap.Width), float64(max(1, app.canvasViewport.H-32))/float64(app.instMap.Height)))
	}
	scale = max(minimum, min(8, scale))
	ratio := float32(scale / app.zoomScale)
	app.canvasOffset.X = x - (x-app.canvasOffset.X)*ratio
	app.canvasOffset.Y = y - (y-app.canvasOffset.Y)*ratio
	app.zoomScale = scale
	app.lastPickValid = false
	app.invalidateCanvas()
}

func (app *ViewerApp) focusSelectedCell() {
	if app.selectedID == 0 {
		return
	}
	app.centerSelection = true
	app.keepCanvasPosition = false
	app.invalidateCanvas()
}

func (app *ViewerApp) updateCanvasBounds(c *ui.Context, r ui.Rect) {
	if r.W <= 0 || r.H <= 0 || app.instMap == nil {
		if app.instMap != nil {
			c.AnimationFrame()
		}
		return
	}
	previous := app.canvasViewport
	app.canvasViewport = r
	if previous.W > 0 && previous.H > 0 && previous != r {
		if app.keepCanvasPosition {
			app.canvasOffset.X += previous.X - r.X
			app.canvasOffset.Y += previous.Y - r.Y
		} else if previous.W != r.W || previous.H != r.H {
			app.canvasOffset.X += (r.W - previous.W) / 2
			app.canvasOffset.Y += (r.H - previous.H) / 2
		}
		app.keepCanvasPosition = false
	}
	if app.fitPending {
		app.zoomScale = min(1, min(float64(max(1, r.W-32))/float64(app.instMap.Width), float64(max(1, r.H-32))/float64(app.instMap.Height)))
		app.canvasOffset.X = (r.W - float32(float64(app.instMap.Width)*app.zoomScale)) / 2
		app.canvasOffset.Y = (r.H - float32(float64(app.instMap.Height)*app.zoomScale)) / 2
		app.fitPending = false
	}
	if app.centerSelection {
		if cell, ok := app.cellMetrics[app.selectedID]; ok {
			app.canvasOffset.X = r.W/2 - float32(float64(cell.MinX+cell.MaxX+1)*app.zoomScale/2)
			app.canvasOffset.Y = r.H/2 - float32(float64(cell.MinY+cell.MaxY+1)*app.zoomScale/2)
		}
		app.centerSelection = false
	}
	if previous != r {
		c.AnimationFrame()
	}
}

func (app *ViewerApp) selectionRect() (ui.Rect, bool) {
	cell, ok := app.cellMetrics[app.selectedID]
	if !ok || app.selectedID == 0 {
		return ui.Rect{}, false
	}
	x := app.canvasOffset.X + float32(float64(cell.MinX+cell.MaxX+1)*app.zoomScale/2)
	y := app.canvasOffset.Y + float32(float64(cell.MinY+cell.MaxY+1)*app.zoomScale/2)
	w := max(24, float32(float64(cell.MaxX-cell.MinX+1)*app.zoomScale)+12)
	h := max(24, float32(float64(cell.MaxY-cell.MinY+1)*app.zoomScale)+12)
	return ui.Rect{X: x - w/2, Y: y - h/2, W: w, H: h}, true
}

func (app *ViewerApp) drawSelection(p *ui.Painter, viewport ui.Rect) {
	r, ok := app.selectionRect()
	if !ok {
		return
	}
	r.X += viewport.X
	r.Y += viewport.Y
	if r.X+r.W < viewport.X || r.X > viewport.X+viewport.W || r.Y+r.H < viewport.Y || r.Y > viewport.Y+viewport.H {
		return
	}
	p.Stroke(r, ui.RGB(15, 23, 42), 4, 6)
	p.Stroke(r, ui.RGB(255, 255, 255), 4, 4)
	p.Stroke(r, ui.RGB(0, 110, 255), 4, 2)
	label := fmt.Sprintf("#%d", app.selectedID)
	w := float32(len(label))*9 + 16
	x := max(viewport.X+4, min(r.X, viewport.X+viewport.W-w-4))
	y := max(viewport.Y+4, min(r.Y-26, viewport.Y+viewport.H-26))
	p.Fill(ui.Rect{X: x, Y: y, W: w, H: 23}, ui.RGB(0, 88, 220), 4)
	p.Text(x+8, y+3, label, 14, ui.RGB(255, 255, 255))
}

func (app *ViewerApp) canvasImagePoint(x, y float32) (int, int, bool) {
	if app.instMap == nil || app.zoomScale <= 0 {
		return 0, 0, false
	}
	ix := int(math.Floor(float64(x-app.canvasOffset.X) / app.zoomScale))
	iy := int(math.Floor(float64(y-app.canvasOffset.Y) / app.zoomScale))
	if ix < 0 || iy < 0 || ix >= app.instMap.Width || iy >= app.instMap.Height {
		return ix, iy, false
	}
	return ix, iy, true
}

func (app *ViewerApp) canvasCellAt(x, y float32) uint32 {
	ix, iy, inside := app.canvasImagePoint(x, y)
	if !inside {
		return 0
	}
	ids := InstanceIDsAt(app.instMap, ix, iy)
	if len(ids) == 0 {
		return 0
	}
	return ids[0]
}

func (app *ViewerApp) selectCanvasCell(x, y float32) {
	ix, iy, inside := app.canvasImagePoint(x, y)
	if !inside {
		app.selectCell(0)
		app.lastPickValid = false
		return
	}
	ids := InstanceIDsAt(app.instMap, ix, iy)
	if len(ids) == 0 {
		app.selectCell(0)
		app.lastPickValid = false
		return
	}
	index := 0
	pickX, pickY := x+app.canvasViewport.X, y+app.canvasViewport.Y
	if app.lastPickValid && app.lastPickX == pickX && app.lastPickY == pickY && slices.Equal(app.lastPickIDs, ids) {
		if previous := slices.Index(ids, app.selectedID); previous >= 0 {
			index = (previous + 1) % len(ids)
		}
	}
	app.selectCell(ids[index])
	app.lastPickX, app.lastPickY = pickX, pickY
	app.lastPickValid = true
	app.lastPickIDs = ids
}

func (app *ViewerApp) handleCanvasInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputScroll:
		if ev.DY != 0 {
			app.zoomStepAt(ev.X, ev.Y, ev.DY < 0)
			return true
		}
	case ui.InputZoom:
		if ev.Scale > 0 {
			app.setZoomAt(app.zoomScale*float64(ev.Scale), ev.X, ev.Y)
			return true
		}
	case ui.InputKeyDown:
		switch ev.Key {
		case ui.KeySpace:
			app.spacePan = true
		case ui.Key0:
			app.fitWindow()
		case ui.Key1:
			app.setZoomAt(1, app.canvasViewport.W/2, app.canvasViewport.H/2)
		case ui.KeyEqual:
			app.zoomIn()
		case ui.KeyMinus:
			app.zoomOut()
		case ui.KeyW, ui.KeyUp:
			app.canvasOffset.Y += 64
		case ui.KeyS, ui.KeyDown:
			app.canvasOffset.Y -= 64
		case ui.KeyA, ui.KeyLeft:
			app.canvasOffset.X += 64
		case ui.KeyD, ui.KeyRight:
			app.canvasOffset.X -= 64
		default:
			return false
		}
		return true
	case ui.InputKeyUp:
		if ev.Key == ui.KeySpace {
			app.spacePan = false
			return true
		}
	case ui.InputPointerDown:
		if ev.Button == 0 || ev.Button == 2 {
			app.panning = true
			app.panMoved = false
			app.panStartX, app.panStartY = ev.X, ev.Y
			app.panOrigin = app.canvasOffset
			app.panSelect = ev.Button == 0 && !app.spacePan
			return true
		}
	case ui.InputPointerMove:
		if app.panning {
			dx, dy := ev.X-app.panStartX, ev.Y-app.panStartY
			if dx*dx+dy*dy >= 16 {
				app.panMoved = true
				app.lastPickValid = false
			}
			if app.panMoved {
				app.canvasOffset = ui.Point{X: app.panOrigin.X + dx, Y: app.panOrigin.Y + dy}
			}
			return true
		}
		previousHover := app.hoverText
		x, y, inside := app.canvasImagePoint(ev.X, ev.Y)
		if inside {
			ids := InstanceIDsAt(app.instMap, x, y)
			if len(ids) == 1 {
				app.hoverText = fmt.Sprintf("坐标: (%d, %d) | 悬停实例: #%d", x, y, ids[0])
			} else if len(ids) > 1 {
				labels := make([]string, len(ids))
				for index, id := range ids {
					labels[index] = fmt.Sprintf("#%d", id)
				}
				app.hoverText = fmt.Sprintf("坐标: (%d, %d) | 重叠实例: %s | 重复单击切换", x, y, strings.Join(labels, ", "))
			} else {
				app.hoverText = fmt.Sprintf("坐标: (%d, %d) | 背景", x, y)
			}
		} else {
			app.hoverText = ""
		}
		return app.hoverText != previousHover
	case ui.InputPointerUp:
		if app.panning {
			app.panning = false
			if !ev.Canceled && !app.panMoved && app.panSelect {
				app.selectCanvasCell(ev.X, ev.Y)
			} else if ev.Canceled {
				app.lastPickValid = false
			}
			return true
		}
	}
	return false
}

func (app *ViewerApp) renderCanvas(c *ui.Context) {
	app.spacePan = c.KeyDown(ui.KeySpace)
	label := "图像画布"
	if app.selectedID > 0 {
		label = fmt.Sprintf("图像画布 · 实例 #%d", app.selectedID)
	}
	cursor := ui.CursorGrab
	if app.panning {
		cursor = ui.CursorGrabbing
	}
	canvas := ui.Box(c.Key("image-canvas")).Grow(1).MinWidth(0).MinHeight(80).Clip().Focusable().Label(label).Cursor(cursor)
	app.updateCanvasBounds(c, canvas.Bounds())
	canvas.HandleInput(app.handleCanvasInput).Draw(func(p *ui.Painter, r ui.Rect) {
		if r != app.canvasViewport {
			p.AnimationFrame()
		}
		p.Fill(r, ui.RGB(235, 239, 245), 0)
		p.Clip(r, 0, func() {
			if app.instMap.Sparse {
				v := ViewportSpec{Width: max(1, int(math.Ceil(float64(r.W)))), Height: max(1, int(math.Ceil(float64(r.H)))), Scale: app.zoomScale, OffsetX: float64(app.canvasOffset.X), OffsetY: float64(app.canvasOffset.Y)}
				bitmap := app.viewportBitmap(v)
				destination := ui.Rect{X: r.X + float32(v.OffsetX-app.viewportSpec.OffsetX), Y: r.Y + float32(v.OffsetY-app.viewportSpec.OffsetY), W: float32(app.viewportSpec.Width), H: float32(app.viewportSpec.Height)}
				p.Image(bitmap, destination, ui.Contain)
			} else {
				imageRect := ui.Rect{X: r.X + app.canvasOffset.X, Y: r.Y + app.canvasOffset.Y, W: float32(float64(app.instMap.Width) * app.zoomScale), H: float32(float64(app.instMap.Height) * app.zoomScale)}
				p.Image(app.rendered, imageRect, ui.Contain)
			}
			app.drawSelection(p, r)
		})
	})
}
