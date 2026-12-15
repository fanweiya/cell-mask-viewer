package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

var countImagePattern = regexp.MustCompile(`(?i)^(.+)_count_(BF|FL[0-9]+)$`)

func baseImageNames(maskPath string) []string {
	name := strings.TrimSuffix(filepath.Base(maskPath), filepath.Ext(maskPath))
	for _, suffix := range []string{"_multimasks", "_mask"} {
		if strings.HasSuffix(strings.ToLower(name), suffix) {
			name = name[:len(name)-len(suffix)]
		}
	}
	// count 结果图包含已绘制的轮廓，只匹配同一视野和通道的原图。
	if match := countImagePattern.FindStringSubmatch(name); match != nil {
		source := match[1] + "_source_" + match[2]
		return []string{source, source + "_src"}
	}
	return []string{name}
}

func findBaseImage(maskPath string) (string, error) {
	directory := filepath.Dir(maskPath)
	names := baseImageNames(maskPath)
	for _, dir := range []string{directory, filepath.Join(directory, "labelme"), filepath.Dir(directory)} {
		for _, name := range names {
			for _, extension := range []string{".jpg", ".jpeg", ".png", ".bmp", ".tif", ".tiff"} {
				path := filepath.Join(dir, name+extension)
				if strings.EqualFold(filepath.Clean(path), filepath.Clean(maskPath)) {
					continue
				}
				info, err := os.Stat(longPath(path))
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return "", err
				}
				if !info.IsDir() {
					return path, nil
				}
			}
		}
	}
	return "", nil
}

func readBaseImage(path string) (image.Image, error) {
	f, err := os.Open(longPath(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	config, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if int64(config.Width)*int64(config.Height) > densePixelLimit {
		return OpenWICRegionImage(path, 16<<20)
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	return img, err
}

func maskWithBaseImage(m *InstanceMap, img image.Image) (*InstanceMap, error) {
	if m == nil {
		return nil, fmt.Errorf("请先打开掩码")
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if m.CanvasSizeKnown && (width != m.Width || height != m.Height) {
		return nil, fmt.Errorf("底图尺寸 %dx%d 与 TIFF 完整图像尺寸 %dx%d 不同", width, height, m.Width, m.Height)
	}
	requiredWidth, requiredHeight := m.RequiredWidth, m.RequiredHeight
	if requiredWidth == 0 || requiredHeight == 0 {
		requiredWidth, requiredHeight = m.Width, m.Height
	}
	if width < requiredWidth || height < requiredHeight {
		return nil, fmt.Errorf("底图尺寸 %dx%d 无法包含掩码范围 %dx%d", width, height, requiredWidth, requiredHeight)
	}
	if width == m.Width && height == m.Height {
		return m, nil
	}
	resized := *m
	resized.Width, resized.Height = width, height
	if m.Sparse {
		return &resized, nil
	}
	if int64(width)*int64(height) > densePixelLimit {
		resized.Instances = append([]InstanceMask(nil), m.Instances...)
		resized.makeSparse()
		return &resized, nil
	}
	resized.Labels = make([]uint32, width*height)
	for row := 0; row < min(height, m.Height); row++ {
		copy(resized.Labels[row*width:row*width+min(width, m.Width)], m.Labels[row*m.Width:row*m.Width+min(width, m.Width)])
	}
	return &resized, nil
}

func (app *ViewerApp) visibleBaseImage() image.Image {
	if app.baseHidden {
		return nil
	}
	return app.baseImage
}

func (app *ViewerApp) toggleBaseImage() {
	if app.baseImage == nil {
		return
	}
	app.baseHidden = !app.baseHidden
	app.refreshRender()
}

func (app *ViewerApp) setBaseImage(path string) error {
	img, err := readBaseImage(path)
	if err != nil {
		return err
	}
	instMap, err := maskWithBaseImage(app.instMap, img)
	if err != nil {
		if closer, ok := img.(interface{ Close() error }); ok {
			if closeErr := closer.Close(); closeErr != nil {
				return closeErr
			}
		}
		return err
	}
	if closer, ok := app.baseImage.(interface{ Close() error }); ok {
		if err := closer.Close(); err != nil {
			return err
		}
	}
	app.instMap = instMap
	app.baseImage = img
	app.baseHidden = false
	app.updateMaskStatus()
	app.statusText += " | 底图: " + filepath.Base(path)
	return nil
}

func (app *ViewerApp) loadBaseImage(path string) {
	if err := app.setBaseImage(path); err != nil {
		app.statusText = fmt.Sprintf("加载底图失败: %v", err)
		app.invalidateCanvas()
		return
	}
	app.refreshRender()
	app.fitWindow()
}

func (app *ViewerApp) updateMaskStatus() {
	app.statusText = fmt.Sprintf("文件: %s | 尺寸: %dx%d | 实例总数: %d",
		filepath.Base(app.maskPath), app.instMap.Width, app.instMap.Height, app.instMap.TotalCells)
}
