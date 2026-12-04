package main

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"
)

func TestWICRegionMatchesNativeReferenceAndReleasesResources(t *testing.T) {
	path := filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg")
	img, err := OpenWICRegionImage(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	full, err := img.ReadRegion(img.Bounds(), img.Bounds().Dx(), img.Bounds().Dy())
	if err != nil {
		t.Fatal(err)
	}
	rect := image.Rect(1421, 964, 1559, 1149)
	part, err := img.ReadRegion(rect, rect.Dx(), rect.Dy())
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < rect.Dy(); y++ {
		for x := 0; x < rect.Dx(); x++ {
			want := full.RGBAAt(x+rect.Min.X, y+rect.Min.Y)
			if part.RGBAAt(x, y) != want || color.RGBAModel.Convert(img.At(x+rect.Min.X, y+rect.Min.Y)) != want {
				t.Fatal("WIC区域像素与原始解码不同")
			}
		}
	}
	if cache, _, _, _ := img.Stats(); cache > 1<<20 {
		t.Fatal("WIC像素缓存超过预算")
	}
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := img.ReadRegion(rect, rect.Dx(), rect.Dy()); err == nil {
		t.Fatal("关闭后仍然接受区域读取")
	}
}

func TestViewportReadsBaseImageInOneRegion(t *testing.T) {
	path := filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg")
	img, err := OpenWICRegionImage(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	m := sparseCopy(organoidCanvasMask(t))
	m, err = maskWithBaseImage(m, img)
	if err != nil {
		t.Fatal(err)
	}
	v := ViewportSpec{Width: 320, Height: 240, Scale: 1, OffsetX: -1000, OffsetY: -800}
	got := RenderViewport(m, RenderOptions{MaskVisible: false}, img, v)
	if _, _, copies, _ := img.Stats(); copies != 1 {
		t.Fatalf("视口未采用一次区域读取：%d", copies)
	}
	reference, err := img.ReadRegion(image.Rect(1000, 800, 1320, 1040), 320, 240)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			if got.RGBAAt(x, y) != reference.RGBAAt(x, y) {
				t.Fatal("原图视口坐标不同")
			}
		}
	}
}

func TestReplacingBaseImageClosesOldRegionDecoder(t *testing.T) {
	path := filepath.Join("testdata", "organoid-canvas", "labelme", "sample.jpg")
	img, err := OpenWICRegionImage(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	app := &ViewerApp{instMap: organoidCanvasMask(t), baseImage: img}
	if err := app.setBaseImage(path); err != nil {
		t.Fatal(err)
	}
	if _, err := img.ReadRegion(image.Rect(0, 0, 10, 10), 10, 10); err == nil {
		t.Fatal("替换底图没有关闭旧的区域解码器")
	}
}
