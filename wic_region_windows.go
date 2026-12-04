//go:build windows && (amd64 || arm64)

package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

type wicRegionGUID struct {
	A    uint32
	B, C uint16
	D    [8]byte
}

type wicRegionRect struct{ X, Y, W, H int32 }

var (
	wicRegionOLE          = syscall.NewLazyDLL("ole32.dll")
	wicRegionInitialize   = wicRegionOLE.NewProc("CoInitializeEx")
	wicRegionUninitialize = wicRegionOLE.NewProc("CoUninitialize")
	wicRegionCreate       = wicRegionOLE.NewProc("CoCreateInstance")
	wicRegionConvert      = syscall.NewLazyDLL("windowscodecs.dll").NewProc("WICConvertBitmapSource")
	wicRegionFactoryClass = wicRegionGUID{0xcacaf262, 0x9370, 0x4615, [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	wicRegionFactoryIID   = wicRegionGUID{0xec5ec8a9, 0xc395, 0x4314, [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	wicRegionTransformIID = wicRegionGUID{0x3b16811b, 0x6a43, 0x4ec9, [8]byte{0xb7, 0x13, 0x3d, 0x5a, 0x0c, 0x13, 0xb9, 0x40}}
	wicRegionPBGRA        = wicRegionGUID{0x6fddc324, 0x4e03, 0x4bfe, [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x10}}
)

// COM对象和vtable由Windows分配，使用MyGo相同的原生地址转换方式。
func wicRegionNative(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}

//go:uintptrescapes
func wicRegionCall(object uintptr, slot int, args ...uintptr) uintptr {
	vtable := *(*uintptr)(wicRegionNative(object))
	fn := *(*uintptr)(unsafe.Add(wicRegionNative(vtable), slot*int(unsafe.Sizeof(uintptr(0)))))
	var callArgs [16]uintptr
	callArgs[0] = object
	n := copy(callArgs[1:], args)
	result, _, _ := syscall.SyscallN(fn, callArgs[:n+1]...)
	return result
}

func wicRegionError(operation string, result uintptr) error {
	if int32(uint32(result)) < 0 {
		return fmt.Errorf("WIC %s: HRESULT 0x%08X", operation, uint32(result))
	}
	return nil
}

func wicRegionRelease(object uintptr) {
	if object != 0 {
		wicRegionCall(object, 2)
	}
}

type wicRegionReply struct {
	pixels *image.RGBA
	err    error
}
type wicRegionRequest struct {
	size  image.Point
	rect  image.Rectangle
	reply chan wicRegionReply
	close bool
	crop  bool
}
type wicRegionReady struct {
	bounds image.Rectangle
	native bool
	err    error
}
type wicRegionTile struct {
	pixels *image.RGBA
	stamp  uint64
}

// WICRegionImage 在独占COM线程上读取区域，Bounds始终保持原图尺寸。
// ReadScaledRegion的size是完整缩放图尺寸，rect使用缩放后的全图坐标。
// image.Image的At缓存原分辨率小条带，便于PNG按行导出；视口应优先批量读取区域。
type WICRegionImage struct {
	bounds                 image.Rectangle
	native                 bool
	requests               chan wicRegionRequest
	done                   chan struct{}
	sendMu                 sync.Mutex
	closed                 bool
	cacheMu                sync.Mutex
	cache                  map[image.Point]wicRegionTile
	cacheBytes, cacheLimit int64
	stamp                  uint64
	copies                 atomic.Uint64
}

var _ image.Image = (*WICRegionImage)(nil)

func OpenWICRegionImage(path string, cacheBytes int64) (*WICRegionImage, error) {
	if cacheBytes < 0 {
		return nil, fmt.Errorf("WIC cacheBytes不能为负数")
	}
	if cacheBytes == 0 {
		cacheBytes = 16 << 20
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(abs, `\\?\`) {
		if strings.HasPrefix(abs, `\\`) {
			abs = `\\?\UNC\` + abs[2:]
		} else {
			abs = `\\?\` + abs
		}
	}
	filename, err := syscall.UTF16FromString(abs)
	if err != nil {
		return nil, err
	}
	img := &WICRegionImage{requests: make(chan wicRegionRequest), done: make(chan struct{}), cache: make(map[image.Point]wicRegionTile), cacheLimit: cacheBytes}
	ready := make(chan wicRegionReady, 1)
	go img.worker(filename, ready)
	result := <-ready
	if result.err != nil {
		<-img.done
		return nil, result.err
	}
	img.bounds, img.native = result.bounds, result.native
	return img, nil
}

func (img *WICRegionImage) Bounds() image.Rectangle { return img.bounds }
func (img *WICRegionImage) ColorModel() color.Model { return color.RGBAModel }

func (img *WICRegionImage) ReadRegion(rect image.Rectangle, width, height int) (*image.RGBA, error) {
	if rect.Empty() || !rect.In(img.bounds) || width <= 0 || height <= 0 || width > 0x7fffffff || height > 0x7fffffff {
		return nil, fmt.Errorf("WIC原图区域或输出尺寸无效: %v -> %dx%d", rect, width, height)
	}
	if width == rect.Dx() && height == rect.Dy() {
		return img.ReadScaledRegion(img.bounds.Size(), rect)
	}
	if int64(width)*int64(height) > int64(^uint32(0))/4 {
		return nil, fmt.Errorf("WIC区域输出超过单次CopyPixels范围: %dx%d", width, height)
	}
	return img.request(wicRegionRequest{size: image.Pt(width, height), rect: rect, crop: true})
}

func (img *WICRegionImage) ReadScaledRegion(size image.Point, rect image.Rectangle) (*image.RGBA, error) {
	if size.X <= 0 || size.Y <= 0 || size.X > img.bounds.Dx() || size.Y > img.bounds.Dy() {
		return nil, fmt.Errorf("WIC缩放尺寸无效: %v，原图%v", size, img.bounds.Size())
	}
	if rect.Empty() || !rect.In(image.Rectangle{Max: size}) {
		return nil, fmt.Errorf("WIC读取区域%v超出缩放图%v", rect, size)
	}
	if int64(rect.Dx())*int64(rect.Dy()) > int64(^uint32(0))/4 {
		return nil, fmt.Errorf("WIC区域输出超过单次CopyPixels范围: %v", rect)
	}
	return img.request(wicRegionRequest{size: size, rect: rect})
}

func (img *WICRegionImage) request(request wicRegionRequest) (*image.RGBA, error) {
	request.reply = make(chan wicRegionReply, 1)
	img.sendMu.Lock()
	if img.closed {
		img.sendMu.Unlock()
		return nil, fmt.Errorf("WIC图片已经关闭")
	}
	img.requests <- request
	img.sendMu.Unlock()
	result := <-request.reply
	return result.pixels, result.err
}

func (img *WICRegionImage) At(x, y int) color.Color {
	if !image.Pt(x, y).In(img.bounds) {
		return color.RGBA{}
	}
	bandWidth := min(img.bounds.Dx(), max(1, int(img.cacheLimit/8)))
	bandHeight := min(64, max(1, int(img.cacheLimit/(8*int64(bandWidth)))))
	key := image.Pt(x/bandWidth, y/bandHeight)
	img.cacheMu.Lock()
	defer img.cacheMu.Unlock()
	img.stamp++
	tile, ok := img.cache[key]
	if !ok {
		rect := image.Rect(key.X*bandWidth, key.Y*bandHeight, (key.X+1)*bandWidth, (key.Y+1)*bandHeight).Intersect(img.bounds)
		pixels, err := img.ReadRegion(rect, rect.Dx(), rect.Dy())
		if err != nil {
			panic(err)
		}
		tile = wicRegionTile{pixels: pixels}
		img.cacheBytes += int64(len(pixels.Pix))
	}
	tile.stamp = img.stamp
	img.cache[key] = tile
	for img.cacheBytes > img.cacheLimit && len(img.cache) > 0 {
		var oldest image.Point
		oldestStamp := ^uint64(0)
		for candidate, value := range img.cache {
			if value.stamp < oldestStamp {
				oldest, oldestStamp = candidate, value.stamp
			}
		}
		img.cacheBytes -= int64(len(img.cache[oldest].pixels.Pix))
		delete(img.cache, oldest)
	}
	return tile.pixels.RGBAAt(x-key.X*bandWidth, y-key.Y*bandHeight)
}

func (img *WICRegionImage) Stats() (cacheBytes int64, tiles int, copies uint64, nativeTransform bool) {
	img.cacheMu.Lock()
	defer img.cacheMu.Unlock()
	return img.cacheBytes, len(img.cache), img.copies.Load(), img.native
}

func (img *WICRegionImage) Close() error {
	img.sendMu.Lock()
	if !img.closed {
		img.closed = true
		img.requests <- wicRegionRequest{close: true}
	}
	img.sendMu.Unlock()
	<-img.done
	img.cacheMu.Lock()
	clear(img.cache)
	img.cacheBytes = 0
	img.cacheMu.Unlock()
	return nil
}

type wicRegionSource struct {
	scaler, converted uintptr
	stamp             uint64
}

func (img *WICRegionImage) worker(filename []uint16, ready chan<- wicRegionReady) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(img.done)
	hr, _, _ := wicRegionInitialize.Call(0, 0)
	if err := wicRegionError("CoInitializeEx", hr); err != nil {
		ready <- wicRegionReady{err: err}
		return
	}
	defer wicRegionUninitialize.Call()
	var factory, decoder, frame uintptr
	hr, _, _ = wicRegionCreate.Call(uintptr(unsafe.Pointer(&wicRegionFactoryClass)), 0, 1, uintptr(unsafe.Pointer(&wicRegionFactoryIID)), uintptr(unsafe.Pointer(&factory)))
	if err := wicRegionError("CreateFactory", hr); err != nil {
		ready <- wicRegionReady{err: err}
		return
	}
	defer wicRegionRelease(factory)
	hr = wicRegionCall(factory, 3, uintptr(unsafe.Pointer(&filename[0])), 0, 0x80000000, 0, uintptr(unsafe.Pointer(&decoder)))
	runtime.KeepAlive(filename)
	if err := wicRegionError("CreateDecoderFromFilename", hr); err != nil {
		ready <- wicRegionReady{err: err}
		return
	}
	defer wicRegionRelease(decoder)
	hr = wicRegionCall(decoder, 13, 0, uintptr(unsafe.Pointer(&frame)))
	if err := wicRegionError("GetFrame", hr); err != nil {
		ready <- wicRegionReady{err: err}
		return
	}
	defer wicRegionRelease(frame)
	var width, height uint32
	hr = wicRegionCall(frame, 3, uintptr(unsafe.Pointer(&width)), uintptr(unsafe.Pointer(&height)))
	if err := wicRegionError("GetSize", hr); err != nil {
		ready <- wicRegionReady{err: err}
		return
	}
	if width == 0 || height == 0 || width > 0x7fffffff || height > 0x7fffffff {
		ready <- wicRegionReady{err: fmt.Errorf("WIC图像尺寸无效: %dx%d", width, height)}
		return
	}
	var transform uintptr
	query := wicRegionCall(frame, 0, uintptr(unsafe.Pointer(&wicRegionTransformIID)), uintptr(unsafe.Pointer(&transform)))
	if err := wicRegionError("QuerySourceTransform", query); err != nil && uint32(query) != 0x80004002 {
		ready <- wicRegionReady{err: err}
		return
	}
	native := transform != 0
	wicRegionRelease(transform)
	ready <- wicRegionReady{bounds: image.Rect(0, 0, int(width), int(height)), native: native}
	sources := make(map[image.Point]wicRegionSource)
	defer func() {
		for _, source := range sources {
			wicRegionRelease(source.converted)
			wicRegionRelease(source.scaler)
		}
	}()
	var stamp uint64
	for request := range img.requests {
		if request.close {
			return
		}
		if request.crop {
			pixels, err := wicRegionCrop(factory, frame, request.rect, request.size)
			if err == nil {
				img.copies.Add(1)
			}
			request.reply <- wicRegionReply{pixels: pixels, err: err}
			continue
		}
		stamp++
		source, ok := sources[request.size]
		if !ok {
			var err error
			source, err = wicRegionMakeSource(factory, frame, image.Pt(int(width), int(height)), request.size)
			if err != nil {
				request.reply <- wicRegionReply{err: err}
				continue
			}
		}
		source.stamp = stamp
		sources[request.size] = source
		for len(sources) > 4 {
			var oldest image.Point
			oldestStamp := ^uint64(0)
			for key, value := range sources {
				if value.stamp < oldestStamp {
					oldest, oldestStamp = key, value.stamp
				}
			}
			wicRegionRelease(sources[oldest].converted)
			wicRegionRelease(sources[oldest].scaler)
			delete(sources, oldest)
		}
		pixels := image.NewRGBA(image.Rect(0, 0, request.rect.Dx(), request.rect.Dy()))
		rect := wicRegionRect{int32(request.rect.Min.X), int32(request.rect.Min.Y), int32(request.rect.Dx()), int32(request.rect.Dy())}
		hr := wicRegionCall(source.converted, 7, uintptr(unsafe.Pointer(&rect)), uintptr(pixels.Stride), uintptr(len(pixels.Pix)), uintptr(unsafe.Pointer(&pixels.Pix[0])))
		if err := wicRegionError("CopyPixels", hr); err != nil {
			request.reply <- wicRegionReply{err: err}
			continue
		}
		for i := 0; i < len(pixels.Pix); i += 4 {
			pixels.Pix[i], pixels.Pix[i+2] = pixels.Pix[i+2], pixels.Pix[i]
		}
		img.copies.Add(1)
		request.reply <- wicRegionReply{pixels: pixels}
	}
}

func wicRegionMakeSource(factory, frame uintptr, original, size image.Point) (wicRegionSource, error) {
	var source wicRegionSource
	input := frame
	if size != original {
		if err := wicRegionError("CreateBitmapScaler", wicRegionCall(factory, 11, uintptr(unsafe.Pointer(&source.scaler)))); err != nil {
			return source, err
		}
		if err := wicRegionError("InitializeScaler", wicRegionCall(source.scaler, 8, frame, uintptr(size.X), uintptr(size.Y), 3)); err != nil {
			wicRegionRelease(source.scaler)
			return wicRegionSource{}, err
		}
		input = source.scaler
	}
	hr, _, _ := wicRegionConvert.Call(uintptr(unsafe.Pointer(&wicRegionPBGRA)), input, uintptr(unsafe.Pointer(&source.converted)))
	if err := wicRegionError("ConvertPBGRA", hr); err != nil {
		wicRegionRelease(source.scaler)
		return wicRegionSource{}, err
	}
	return source, nil
}

func wicRegionCrop(factory, frame uintptr, rect image.Rectangle, size image.Point) (*image.RGBA, error) {
	var clipper, scaler, converted uintptr
	if err := wicRegionError("CreateBitmapClipper", wicRegionCall(factory, 12, uintptr(unsafe.Pointer(&clipper)))); err != nil {
		return nil, err
	}
	defer wicRegionRelease(clipper)
	r := wicRegionRect{int32(rect.Min.X), int32(rect.Min.Y), int32(rect.Dx()), int32(rect.Dy())}
	if err := wicRegionError("InitializeClipper", wicRegionCall(clipper, 8, frame, uintptr(unsafe.Pointer(&r)))); err != nil {
		return nil, err
	}
	if err := wicRegionError("CreateBitmapScaler", wicRegionCall(factory, 11, uintptr(unsafe.Pointer(&scaler)))); err != nil {
		return nil, err
	}
	defer wicRegionRelease(scaler)
	if err := wicRegionError("InitializeScaler", wicRegionCall(scaler, 8, clipper, uintptr(size.X), uintptr(size.Y), 3)); err != nil {
		return nil, err
	}
	hr, _, _ := wicRegionConvert.Call(uintptr(unsafe.Pointer(&wicRegionPBGRA)), scaler, uintptr(unsafe.Pointer(&converted)))
	if err := wicRegionError("ConvertCroppedPBGRA", hr); err != nil {
		return nil, err
	}
	defer wicRegionRelease(converted)
	pixels := image.NewRGBA(image.Rectangle{Max: size})
	if err := wicRegionError("CopyCroppedPixels", wicRegionCall(converted, 7, 0, uintptr(pixels.Stride), uintptr(len(pixels.Pix)), uintptr(unsafe.Pointer(&pixels.Pix[0])))); err != nil {
		return nil, err
	}
	for i := 0; i < len(pixels.Pix); i += 4 {
		pixels.Pix[i], pixels.Pix[i+2] = pixels.Pix[i+2], pixels.Pix[i]
	}
	return pixels, nil
}
