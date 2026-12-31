package main

import (
	"image"
	"image/color"

	"github.com/egoist/mygo/ui"
)

func (app *ViewerApp) viewportBitmap(v ViewportSpec) *ui.Bitmap {
	imageBounds := image.Rect(0, 0, app.instMap.Width, app.instMap.Height)
	needed := v.sourceBounds().Intersect(imageBounds)
	changed := app.viewportBase == nil || app.viewportSpec.Scale != v.Scale || !needed.In(app.viewportSpec.sourceBounds())
	if changed {
		cached := v
		if !imageBounds.In(v.sourceBounds()) {
			cached.Width += 256
			cached.Height += 256
			cached.OffsetX += 128
			cached.OffsetY += 128
		}
		app.viewportBase = RenderViewport(app.instMap, app.renderOptions(0), app.visibleBaseImage(), cached)
		app.viewportSpec = cached
	}
	if changed || app.viewportDirty || app.viewportSelected != app.selectedID {
		display := app.viewportBase
		if app.selectedID != 0 && app.maskVisible {
			display = image.NewRGBA(app.viewportBase.Bounds())
			copy(display.Pix, app.viewportBase.Pix)
			paintViewportSelection(display, app.instMap, app.renderOptions(app.selectedID), prepareViewport(app.viewportSpec))
		}
		if app.rendered == nil {
			app.rendered = ui.NewBitmap(display).Pixelated()
		} else {
			app.rendered.Update(display)
		}
		app.viewportSelected = app.selectedID
		app.viewportDirty = false
	}
	return app.rendered
}

// renderedExport 只缓存 PNG 编码器当前访问的图像行，保留原图导出尺寸。
type renderedExport struct {
	m    *InstanceMap
	opts RenderOptions
	base image.Image
	band *image.RGBA
	top  int
}

func (r *renderedExport) ColorModel() color.Model { return color.RGBAModel }
func (r *renderedExport) Opaque() bool            { return true }
func (r *renderedExport) Bounds() image.Rectangle { return image.Rect(0, 0, r.m.Width, r.m.Height) }
func (r *renderedExport) At(x, y int) color.Color {
	if !image.Pt(x, y).In(r.Bounds()) {
		return color.RGBA{}
	}
	if r.band == nil || y < r.top || y >= r.top+r.band.Bounds().Dy() {
		r.top = y / 32 * 32
		r.band = RenderViewport(r.m, r.opts, r.base, ViewportSpec{Width: r.m.Width, Height: min(32, r.m.Height-r.top), Scale: 1, OffsetY: -float64(r.top)})
	}
	return r.band.RGBAAt(x, y-r.top)
}
