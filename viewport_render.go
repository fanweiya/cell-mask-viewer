package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
)

type ViewportSpec struct {
	Width, Height           int
	Scale, OffsetX, OffsetY float64
}

// checkedViewport 是入口一次校验并算好源矩形的视口；逐实例绘制只求交，
// 不再对同一视口重复 validate。缓存尺寸改变时重新 prepare。
type checkedViewport struct {
	spec   ViewportSpec
	source image.Rectangle
}

func prepareViewport(v ViewportSpec) checkedViewport {
	v.validate()
	source := image.Rect(int(math.Floor(-v.OffsetX/v.Scale)), int(math.Floor(-v.OffsetY/v.Scale)), int(math.Ceil((float64(v.Width)-v.OffsetX)/v.Scale)), int(math.Ceil((float64(v.Height)-v.OffsetY)/v.Scale)))
	return checkedViewport{spec: v, source: source}
}

func (v ViewportSpec) sourceBounds() image.Rectangle {
	return prepareViewport(v).source
}

func (v ViewportSpec) validate() {
	maxInt := int(^uint(0) >> 1)
	if v.Width <= 0 || v.Height <= 0 || v.Width > maxInt/4/v.Height || math.IsNaN(v.Scale) || math.IsInf(v.Scale, 0) || v.Scale <= 0 || math.IsNaN(v.OffsetX) || math.IsInf(v.OffsetX, 0) || math.IsNaN(v.OffsetY) || math.IsInf(v.OffsetY, 0) {
		panic(fmt.Sprintf("视口参数无效：尺寸=%dx%d，缩放=%g，位置=%g,%g", v.Width, v.Height, v.Scale, v.OffsetX, v.OffsetY))
	}
	for _, value := range []float64{-v.OffsetX / v.Scale, -v.OffsetY / v.Scale, (float64(v.Width) - v.OffsetX) / v.Scale, (float64(v.Height) - v.OffsetY) / v.Scale} {
		if math.IsInf(value, 0) || value <= -float64(maxInt) || value >= float64(maxInt) {
			panic(fmt.Sprintf("视口源坐标超出整数范围：%g", value))
		}
	}
}

func RenderViewport(m *InstanceMap, opts RenderOptions, base image.Image, spec ViewportSpec) *image.RGBA {
	checked := prepareViewport(spec)
	v := checked.spec
	validateRenderInput(m, opts)
	out := image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
	var region image.Image
	var regionRect image.Rectangle
	if base != nil {
		if source, ok := base.(interface {
			ReadRegion(image.Rectangle, int, int) (*image.RGBA, error)
		}); ok {
			regionRect = checked.source.Intersect(base.Bounds())
			if !regionRect.Empty() {
				var err error
				region, err = source.ReadRegion(regionRect, max(1, int(math.Ceil(float64(regionRect.Dx())*min(v.Scale, 1)))), max(1, int(math.Ceil(float64(regionRect.Dy())*min(v.Scale, 1)))))
				if err != nil {
					panic(err)
				}
			}
		}
	}
	for y := 0; y < v.Height; y++ {
		sy := int(math.Floor((float64(y) + 0.5 - v.OffsetY) / v.Scale))
		for x := 0; x < v.Width; x++ {
			sx := int(math.Floor((float64(x) + 0.5 - v.OffsetX) / v.Scale))
			c := color.RGBA{235, 239, 245, 255}
			if sx >= 0 && sy >= 0 && sx < m.Width && sy < m.Height {
				c = color.RGBA{20, 20, 24, 255}
				if region != nil && image.Pt(sx, sy).In(regionRect) {
					b := region.Bounds()
					c = color.RGBAModel.Convert(region.At(b.Min.X+(sx-regionRect.Min.X)*b.Dx()/regionRect.Dx(), b.Min.Y+(sy-regionRect.Min.Y)*b.Dy()/regionRect.Dy())).(color.RGBA)
				} else if base != nil {
					c = color.RGBAModel.Convert(base.At(sx, sy)).(color.RGBA)
				}
				if c.A != 255 {
					c.R += uint8(20 * (255 - int(c.A)) / 255)
					c.G += uint8(20 * (255 - int(c.A)) / 255)
					c.B += uint8(24 * (255 - int(c.A)) / 255)
					c.A = 255
				}
			}
			i := out.PixOffset(x, y)
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c.R, c.G, c.B, c.A
		}
	}
	if !opts.MaskVisible {
		return out
	}
	if !m.Sparse {
		bounds := image.Rect(0, 0, m.Width, m.Height)
		source := checked.source.Inset(-2).Intersect(bounds)
		if source.Empty() {
			return out
		}
		window := m
		windowBase := base
		if len(m.Instances) == 0 && source != bounds {
			window = &InstanceMap{Width: source.Dx(), Height: source.Dy(), TotalCells: m.TotalCells}
			window.Labels = make([]uint32, window.Width*window.Height)
			for y := 0; y < window.Height; y++ {
				start := (source.Min.Y+y)*m.Width + source.Min.X
				copy(window.Labels[y*window.Width:(y+1)*window.Width], m.Labels[start:start+window.Width])
			}
			if base != nil {
				crop := image.NewRGBA(image.Rect(0, 0, window.Width, window.Height))
				draw.Draw(crop, crop.Bounds(), base, base.Bounds().Min.Add(source.Min), draw.Src)
				windowBase = crop
			}
		} else {
			source = bounds
		}
		full := RenderInstances(window, opts, windowBase)
		for y := 0; y < v.Height; y++ {
			sy := int(math.Floor((float64(y) + 0.5 - v.OffsetY) / v.Scale))
			for x := 0; x < v.Width; x++ {
				sx := int(math.Floor((float64(x) + 0.5 - v.OffsetX) / v.Scale))
				if image.Pt(sx, sy).In(source) {
					out.SetRGBA(x, y, full.RGBAAt(sx-source.Min.X, sy-source.Min.Y))
				}
			}
		}
		return out
	}
	indices := m.instancesIn(checked.source)
	alpha := uint8(math.Round(max(0, min(1, opts.Opacity)) * 255))
	if opts.Mode == ModeBoth {
		alpha /= 2
	}
	instanceColor := func(id uint32) color.RGBA {
		if opts.ColorMode == ColorUniform {
			id = 1
		}
		return GoldenRatioColor(id, opts.Seed)
	}
	if opts.Mode != ModeOutline {
		for _, i := range indices {
			c := instanceColor(m.Instances[i].ID)
			c.A = alpha
			paintViewportInstance(out, m.Instances[i], c, false, opts.StrokeWidth, checked)
		}
	}
	if opts.Mode != ModeFill {
		for _, i := range indices {
			paintViewportInstance(out, m.Instances[i], instanceColor(m.Instances[i].ID), true, opts.StrokeWidth, checked)
		}
	}
	paintViewportSelection(out, m, opts, checked)
	return out
}

func paintViewportSelection(out *image.RGBA, m *InstanceMap, opts RenderOptions, checked checkedViewport) {
	if opts.SelectedID == 0 || !opts.MaskVisible {
		return
	}
	for _, i := range m.instancesIn(checked.source) {
		instance := m.Instances[i]
		if instance.ID != opts.SelectedID {
			continue
		}
		fill := color.RGBA{G: 230, B: 255, A: 220}
		if opts.Mode == ModeOutline {
			fill = color.RGBA{G: 220, B: 240, A: 80}
		}
		paintViewportInstance(out, instance, fill, false, opts.StrokeWidth, checked)
		paintViewportInstance(out, instance, color.RGBA{G: 255, B: 255, A: 255}, true, opts.StrokeWidth, checked)
		return
	}
}

func paintViewportInstance(out *image.RGBA, instance InstanceMask, col color.RGBA, edges bool, stroke int, checked checkedViewport) {
	v := checked.spec
	if col.A == 0 {
		return
	}
	b := instance.Bounds().Intersect(checked.source)
	if b.Empty() {
		return
	}
	screen := image.Rect(int(math.Floor(float64(b.Min.X)*v.Scale+v.OffsetX)), int(math.Floor(float64(b.Min.Y)*v.Scale+v.OffsetY)), int(math.Ceil(float64(b.Max.X)*v.Scale+v.OffsetX)), int(math.Ceil(float64(b.Max.Y)*v.Scale+v.OffsetY))).Intersect(out.Bounds())
	if screen.Empty() {
		return
	}
	coverage := make([]byte, screen.Dx()*screen.Dy())
	mark := func(x0, x1, y int) {
		x0, x1 = max(x0, b.Min.X), min(x1, b.Max.X)
		if x1 <= x0 || y < b.Min.Y || y >= b.Max.Y {
			return
		}
		left := max(screen.Min.X, int(math.Floor(float64(x0)*v.Scale+v.OffsetX)))
		right := min(screen.Max.X, int(math.Ceil(float64(x1)*v.Scale+v.OffsetX)))
		top := max(screen.Min.Y, int(math.Floor(float64(y)*v.Scale+v.OffsetY)))
		bottom := min(screen.Max.Y, int(math.Ceil(float64(y+1)*v.Scale+v.OffsetY)))
		for sy := top; sy < bottom; sy++ {
			row := coverage[(sy-screen.Min.Y)*screen.Dx():]
			for sx := left; sx < right; sx++ {
				row[sx-screen.Min.X] = 1
			}
		}
	}
	if instance.Pixels != nil {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if instance.Contains(x, y) && (!edges || instance.IsEdge(x, y, max(1, min(2, stroke)))) {
					mark(x, x+1, y)
				}
			}
		}
	} else {
		neighbors := [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}
		if stroke > 1 {
			neighbors = append(neighbors, [2]int{-2, 0}, [2]int{2, 0}, [2]int{0, -2}, [2]int{0, 2}, [2]int{-1, -1}, [2]int{1, -1}, [2]int{-1, 1}, [2]int{1, 1})
		}
		first := sort.Search(len(instance.Runs), func(i int) bool { return int(instance.Runs[i].Y)+instance.Y >= b.Min.Y })
		for _, run := range instance.Runs[first:] {
			y := int(run.Y) + instance.Y
			if y >= b.Max.Y {
				break
			}
			if !edges {
				mark(int(run.X0)+instance.X, int(run.X1)+instance.X, y)
				continue
			}
			for _, d := range neighbors {
				instance.missingNeighbor(run, d[0], d[1], func(x0, x1 int) { mark(x0+instance.X, x1+instance.X, y) })
			}
		}
	}
	alpha, inverse := int(col.A), 255-int(col.A)
	for y := screen.Min.Y; y < screen.Max.Y; y++ {
		for x := screen.Min.X; x < screen.Max.X; x++ {
			if coverage[(y-screen.Min.Y)*screen.Dx()+x-screen.Min.X] == 0 {
				continue
			}
			i := out.PixOffset(x, y)
			out.Pix[i] = byte((int(col.R)*alpha + int(out.Pix[i])*inverse) / 255)
			out.Pix[i+1] = byte((int(col.G)*alpha + int(out.Pix[i+1])*inverse) / 255)
			out.Pix[i+2] = byte((int(col.B)*alpha + int(out.Pix[i+2])*inverse) / 255)
			out.Pix[i+3] = 255
		}
	}
}

func (instance InstanceMask) missingNeighbor(run maskRun, dx, dy int, emit func(int, int)) {
	y, left, right := int(run.Y)+dy, int(run.X0), int(run.X1)
	i := sort.Search(len(instance.Runs), func(i int) bool {
		r := instance.Runs[i]
		return int(r.Y) > y || int(r.Y) == y && int(r.X1) > left+dx
	})
	for ; i < len(instance.Runs); i++ {
		r := instance.Runs[i]
		if int(r.Y) != y || int(r.X0)-dx >= right {
			break
		}
		if start := int(r.X0) - dx; start > left {
			emit(left, min(right, start))
		}
		left = max(left, int(r.X1)-dx)
		if left >= right {
			return
		}
	}
	if left < right {
		emit(left, right)
	}
}
