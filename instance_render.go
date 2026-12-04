package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

func renderMaskInstances(m *InstanceMap, opts RenderOptions, baseImg image.Image) *image.RGBA {
	rgba := image.NewRGBA(image.Rect(0, 0, m.Width, m.Height))
	for index := 0; index < len(rgba.Pix); index += 4 {
		rgba.Pix[index], rgba.Pix[index+1], rgba.Pix[index+2], rgba.Pix[index+3] = 20, 20, 24, 255
	}
	if baseImg != nil {
		draw.Draw(rgba, rgba.Bounds(), baseImg, baseImg.Bounds().Min, draw.Over)
	}
	if !opts.MaskVisible {
		return rgba
	}
	strokeWidth := max(1, min(2, opts.StrokeWidth))
	fillAlpha := uint8(math.Round(max(0, min(1, opts.Opacity)) * 255))
	if opts.Mode == ModeBoth {
		fillAlpha /= 2
	}
	instanceColor := func(id uint32) color.RGBA {
		if opts.ColorMode == ColorUniform {
			id = 1
		}
		return GoldenRatioColor(id, opts.Seed)
	}

	// 完成全部实例填充后，分别绘制各自原始 mask 的边缘。
	if opts.Mode != ModeOutline {
		for _, instance := range m.Instances {
			col := instanceColor(instance.ID)
			col.A = fillAlpha
			paintInstanceMask(rgba, instance, col, false, strokeWidth)
		}
	}
	if opts.Mode == ModeOutline || opts.Mode == ModeBoth {
		for _, instance := range m.Instances {
			paintInstanceMask(rgba, instance, instanceColor(instance.ID), true, strokeWidth)
		}
	}
	if opts.SelectedID != 0 {
		for _, instance := range m.Instances {
			if instance.ID != opts.SelectedID {
				continue
			}
			fill := color.RGBA{G: 230, B: 255, A: 220}
			if opts.Mode == ModeOutline {
				fill = color.RGBA{G: 220, B: 240, A: 80}
			}
			paintInstanceMask(rgba, instance, fill, false, strokeWidth)
			paintInstanceMask(rgba, instance, color.RGBA{G: 255, B: 255, A: 255}, true, strokeWidth)
			break
		}
	}
	return rgba
}

func paintInstanceMask(rgba *image.RGBA, instance InstanceMask, col color.RGBA, edgesOnly bool, strokeWidth int) {
	if col.A == 0 {
		return
	}
	alpha, inverse := int(col.A), 255-int(col.A)
	for row := 0; row < instance.Height; row++ {
		for column := 0; column < instance.Width; column++ {
			if instance.Pixels[row*instance.Width+column] == 0 {
				continue
			}
			x, y := instance.X+column, instance.Y+row
			if edgesOnly && !instance.IsEdge(x, y, strokeWidth) {
				continue
			}
			index := rgba.PixOffset(x, y)
			rgba.Pix[index] = uint8((int(col.R)*alpha + int(rgba.Pix[index])*inverse) / 255)
			rgba.Pix[index+1] = uint8((int(col.G)*alpha + int(rgba.Pix[index+1])*inverse) / 255)
			rgba.Pix[index+2] = uint8((int(col.B)*alpha + int(rgba.Pix[index+2])*inverse) / 255)
			rgba.Pix[index+3] = 255
		}
	}
}
