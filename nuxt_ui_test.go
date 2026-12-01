package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestMaskVisibilityConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
		want   bool
	}{
		{name: "缺失字段保留默认显示", config: map[string]any{}, want: true},
		{name: "明确隐藏保持隐藏", config: map[string]any{"mask_visible": false}, want: false},
		{name: "明确显示保持显示", config: map[string]any{"mask_visible": true}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APPDATA", t.TempDir())
			data, err := json.Marshal(tc.config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(getAppConfigPath(), data, 0600); err != nil {
				t.Fatal(err)
			}
			app := &ViewerApp{maskVisible: true}
			app.loadConfig()
			if app.maskVisible != tc.want {
				t.Fatalf("掩码显示状态 = %v，预期 %v", app.maskVisible, tc.want)
			}
		})
	}
}

func TestHelpModalF1OpensWithoutImage(t *testing.T) {
	app := &ViewerApp{
		nuiConfig:   newNuxtUIConfig(),
		mode:        ModeBoth,
		colorMode:   ColorPerInstance,
		opacity:     1,
		zoomScale:   1,
		strokeWidth: 1,
		maskVisible: true,
	}

	tester := ui.NewTester(app.view, 720, 520)
	tester.Key(0, ui.KeyF1)
	if !app.showHelp {
		t.Fatal("没有加载图片时 F1 未打开帮助弹窗")
	}
	if !tester.HasText("快捷键与操作说明") {
		t.Fatal("帮助弹窗没有渲染标题")
	}
	tester.Key(0, ui.KeyF1)
	if app.showHelp {
		t.Fatal("再次按 F1 未关闭帮助弹窗")
	}
}

func TestHelpModalLayoutFitsSmallWindow(t *testing.T) {
	for _, size := range [][2]int{{720, 520}, {1280, 860}} {
		app := &ViewerApp{nuiConfig: newNuxtUIConfig(), mode: ModeBoth, opacity: 1, zoomScale: 1, maskVisible: true, showHelp: true}
		tester := ui.NewTester(app.view, size[0], size[1])
		for _, label := range []string{"快捷键与操作说明", "关闭"} {
			r, ok := tester.Find(label)
			if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
				t.Fatalf("%dx%d 的 %s 超出窗口或未显示：%+v，存在=%v", size[0], size[1], label, r, ok)
			}
		}
		tester.Key(0, ui.KeyEscape)
		if app.showHelp {
			t.Fatal("Esc 没有关闭帮助弹窗")
		}
	}
}

func TestHelpModalF1Closes(t *testing.T) {
	app := &ViewerApp{
		nuiConfig:   newNuxtUIConfig(),
		mode:        ModeBoth,
		colorMode:   ColorPerInstance,
		opacity:     1,
		zoomScale:   1,
		strokeWidth: 1,
		maskVisible: true,
		showHelp:    true,
	}

	tester := ui.NewTester(app.view, 1280, 860)
	tester.Key(0, ui.KeyF1)
	if app.showHelp {
		t.Fatal("F1 did not close the open help modal")
	}
}
