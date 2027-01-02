<div align="center">

<img src="resources/icon.png" width="96" height="96" alt="CellMaskViewer">

# CellMaskViewer

**Inspect cell masks over the original microscopy image.**<br>
Trace overlapping cells, check their boundaries and measure each instance in pixels.

[![Release](https://img.shields.io/github/v/release/fanweiya/cell-mask-viewer?color=2563eb)](https://github.com/fanweiya/cell-mask-viewer/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/fanweiya/cell-mask-viewer/total)](https://github.com/fanweiya/cell-mask-viewer/releases)
[![Stars](https://img.shields.io/github/stars/fanweiya/cell-mask-viewer?style=flat)](https://github.com/fanweiya/cell-mask-viewer/stargazers)
[![CI](https://img.shields.io/github/actions/workflow/status/fanweiya/cell-mask-viewer/ci.yml?branch=main&label=CI)](https://github.com/fanweiya/cell-mask-viewer/actions/workflows/ci.yml)
<br>
[![Windows x64](https://img.shields.io/badge/Windows-x64-0078D4)](https://github.com/fanweiya/cell-mask-viewer/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/fanweiya/cell-mask-viewer?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-MIT-15803d)](LICENSE)

**English** · [简体中文](README.zh-CN.md) &nbsp; | &nbsp; [Download for Windows](https://github.com/fanweiya/cell-mask-viewer/releases/latest/download/CellMaskViewer.exe) · [Sample files](testdata/) · [Changelog](CHANGELOG.md)

</div>

## Try an overlapping mask

1. Run **CellMaskViewer.exe** on Windows x64. The viewer runs as a standalone application.
2. Download the [sample mask](testdata/overlap/b6_mask.tif) and [matching image](testdata/overlap/labelme/b6.jpg). Keep the JPEG beside the TIFF or in a `labelme` subfolder.
3. Drop the TIFF onto the window. Press **B** to toggle the original image and **M** to toggle the mask.
4. Hover over an overlap to see all instance IDs. Click repeatedly at that point to select each cell and compare its area, bounding box and centroid.

The [sample dataset](testdata/README.md) contains 102 instances in this field. Each page stores a separate mask, so a cell behind another one can still be selected and measured.

## Match masks to source images

The viewer searches the mask folder, its `labelme` subfolder and the parent folder, in that order. For brightfield and fluorescence counts it matches both the field and the channel.

| Mask | First choice | Second choice |
| --- | --- | --- |
| `B2_02_count_FL1_multimasks.tif` | `B2_02_source_FL1.jpg` | `B2_02_source_FL1_src.jpg` |
| `B2_02_count_BF_mask.tif` | `B2_02_source_BF.jpg` | `B2_02_source_BF_src.jpg` |

For other filenames, the viewer removes the mask suffix and searches for the matching stem. If it finds no match, it shows the mask alone. Drop a JPG or PNG into the window or use the source image picker to load it manually. The source defines the canvas size and must contain every mask at its recorded coordinates.

## Inspect and export

| Control | Action |
| --- | --- |
| Left click / Esc | Select a cell or clear the selection |
| Previous / Next | Step through IDs and center the selected cell |
| Left or middle drag | Pan, even when the image fits in the window |
| Mouse wheel / 0 | Zoom around the pointer or fit the field to the window |
| B / M | Toggle the source image or mask independently |
| Mask display mode | Show outlines, translucent fills or both |
| Shuffle palette | Change the colors if nearby cells look alike |

Instance 0 is transparent. The viewer spaces hues by the golden ratio. Adjust opacity and choose one- or two-pixel outlines to inspect faint edges. The measurement panel shows the ID, pixel area, bounding rectangle, width, height and centroid. A PNG export uses the visible layers at full resolution and leaves out selection highlights and boxes.

## TIFF formats

| Layout | How it is interpreted |
| --- | --- |
| Single-page `uint16` or `uint32` label image | Pixel values identify instances. Measurements use the labels present in the image. |
| Cropped `uint8` masks, one per page | TIFF tag 270 (`ImageDescription`) holds the crop bounds and optional `image_shape`. Each original mask retains its own contour and area. |

Above 16,777,216 pixels, the viewer stores foreground runs by row and renders the visible area with a small margin for panning. It decodes single-page labels row by row and exports large PNGs in sections.

## Updates and development

Closing the window keeps the app in the notification area. Use the tray menu to reopen it, change display modes, check for updates or quit. The updater verifies the package size and Ed25519 signature. [Releases](https://github.com/fanweiya/cell-mask-viewer/releases) also provides manual downloads.

For a local build, use Windows x64 and the Go version in [go.mod](go.mod). The tests use the images in [testdata](testdata/).

```powershell
go test -count=1 ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o CellMaskViewer.exe .
```

[main.go](main.go) handles the MyGo window, [tiff_reader.go](tiff_reader.go) reads masks and [color_lut.go](color_lut.go) renders colors and edges. Local builds need no signing key. Push a matching version tag to run the [release workflow](.github/workflows/release.yml). Only the signing step reads the project's Ed25519 key from the `update-signing` environment. The workflow signs the manifest and full package and publishes them to GitHub Releases.

The updater tries GitHub Releases directly, then gh-proxy.com and gh-proxy.org for the same public assets if a download or verification fails. It verifies the signed manifest and the package before installation. Older installations use their original address to find the transition release. Restart after updating.

CI quota routing: spending limit/budget 耗尽属额度耗尽、切 240；付款失败/卡异常不切；判定失败/超时默认 route=hosted，不挂发布链。

## License

[MIT](LICENSE)
