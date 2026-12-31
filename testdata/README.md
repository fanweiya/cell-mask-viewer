# Test images and masks

**English** · [简体中文](README.zh-CN.md)

The tests use these AIsoftware2 outputs to check TIFF decoding, instance rendering and canvas interaction. Keep the files at their current relative paths.

| File | Test data |
| --- | --- |
| [`single-page-mask.tif`](single-page-mask.tif) | A 3200 × 2176, 16-bit label image with 1,056 instances. |
| [`cropped-masks.tif`](cropped-masks.tif) | 19 pages of cropped 8-bit masks. |
| [`organoid-masks.tif`](organoid-masks.tif) | 40 pages of cropped 8-bit masks with shape metadata. |
| [`organoid-canvas/sample_mask.tif`](organoid-canvas/sample_mask.tif) | 94 original cropped masks from field B12. |
| [`organoid-canvas/labelme/sample.jpg`](organoid-canvas/labelme/sample.jpg) | The corresponding 3021 × 2941 source image. |
| [`organoid-canvas/single-crop.tif`](organoid-canvas/single-crop.tif) | The first page of the B12 stack, preserving its pixels and coordinates. |
| [`organoid-canvas/single-crop-image-shape.tif`](organoid-canvas/single-crop-image-shape.tif) | The same crop with the source dimensions in `image_shape`. |
| [`organoid-canvas/single-crop-legacy-shape.tif`](organoid-canvas/single-crop-legacy-shape.tif) | The same crop with the source dimensions in the legacy `shape` field. |
| [`overlap/b6_mask.tif`](overlap/b6_mask.tif) | 102 cropped masks with overlapping instances from field B6. |
| [`overlap/labelme/b6.jpg`](overlap/labelme/b6.jpg) | The corresponding 3021 × 2942 source image. |
| [`overlap/b6-instance-golden.json`](overlap/b6-instance-golden.json) | Reference pixels, measurements, four-neighbor outlines at widths of one and two pixels, and the source SHA-256 digest. The reference was computed independently with tifffile, NumPy and SciPy. |

The 32-bit packed single-page format (`cell_index<<8 | cell_mask`) has no sample file here; its decode contract is pinned by the synthetic TIFF in `packed_label_test.go`.
