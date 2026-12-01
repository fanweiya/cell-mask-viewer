package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func newNuxtUIConfig() nui.AppConfig {
	palettes := nui.DefaultPalettes()
	primary, ok := nui.PaletteByName("blue")
	if !ok {
		panic("nui: 缺少 blue 配色")
	}
	neutral, ok := nui.PaletteByName("slate")
	if !ok {
		panic("nui: 缺少 slate 配色")
	}
	palettes.Primary = primary
	palettes.Neutral = neutral
	return nui.AppConfig{
		Mode:  nui.SystemMode,
		Light: nui.NewTheme(false, palettes),
		Dark:  nui.NewTheme(true, palettes),
	}
}

func modeLabel(mode RenderMode) string {
	switch mode {
	case ModeFill:
		return "半透明填充"
	case ModeOutline:
		return "只显示轮廓"
	default:
		return "填充加轮廓"
	}
}

func statusColor(text string) nui.Color {
	switch {
	case strings.Contains(text, "失败"), strings.Contains(text, "不支持"):
		return nui.Error
	case strings.Contains(text, "已成功"), strings.Contains(text, "就绪"):
		return nui.Success
	default:
		return nui.Info
	}
}

func (app *ViewerApp) toolbarButton(c *ui.Context, t nui.Theme, key, label, tip string, icon *ui.SVG, onClick func(), opts nui.ButtonOptions, kbds ...string) {
	if opts.Variant == nui.VariantDefault {
		opts.Variant = nui.Soft
	}
	if opts.Color == nui.ColorDefault {
		opts.Color = nui.Primary
	}
	if opts.Size == nui.SizeDefault {
		opts.Size = nui.SM
	}
	opts.Leading = icon
	opts.AccessibleLabel = label
	button := nui.Button(c.Key(key), t, label, opts)
	button.OnClick(onClick)
	nui.Tooltip(c.Key(key+"-tooltip"), t, button, tip, nui.TooltipOptions{Kbds: kbds})
}
