package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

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
