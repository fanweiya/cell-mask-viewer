# 测试样本

[English](README.md) · **简体中文**

这些文件保留 AIsoftware2 真实分析结果的原始字节，供 TIFF 读取、实例渲染和画布交互测试使用。

| 文件 | 来源 | 内容 |
| --- | --- | --- |
| single-page-mask.tif | cellsegments/result/test_70472/B2_13_source_BF_mask_multimasks.tif | 3200×2176、uint16、1056 个实例 |
| cropped-masks.tif | blue_foci/result/A1_13_output_BF_multimasks.tif | 19 页 uint8 裁剪掩码 |
| organoid-masks.tif | common_organoid/result/C2_01_06_05_multimasks.tif | 40 页 uint8 裁剪掩码，包含 shape 元数据 |
| organoid-canvas/sample_mask.tif | 类器官健康-徐_人健康肠上皮_56/B12_01_source_BF_src (13)_mask.tif | 94 页真实裁剪掩码，保留原始字节 |
| organoid-canvas/labelme/sample.jpg | 同批输出 labelme/B12_01_source_BF_src (13).jpg | 3021×2941 对应原图，保留原始字节 |
| organoid-canvas/single-crop.tif | sample_mask.tif 第 1 页 | 保留真实像素及原始坐标，独立保存为单页 |
| organoid-canvas/single-crop-image-shape.tif | 同一真实第 1 页 | 使用对应原图实际尺寸记录 image_shape |
| organoid-canvas/single-crop-legacy-shape.tif | 同一真实第 1 页 | 使用对应原图实际尺寸记录历史 shape 字段 |
| overlap/b6_mask.tif | 类器官健康-徐_人健康肠上皮_56/B6_01_source_BF_src (14)_mask.tif | 102 页含真实重叠的裁剪 mask，保留原始字节 |
| overlap/labelme/b6.jpg | 同批输出 labelme/B6_01_source_BF_src (14).jpg | 3021×2942 对应原图，保留原始字节 |
| overlap/b6-instance-golden.json | 独立 tifffile、NumPy、SciPy 读取原始 B6 TIFF 计算 | 102 个实例的原始像素、测量和 1/2 像素四邻域轮廓期望值，包含原文件 SHA256 |

测试直接读取相对路径；缺少样本会导致测试失败。

32 位打包单页格式（`cell_index<<8 | cell_mask`）此处无样本文件，解码契约由 `packed_label_test.go` 的合成 TIFF 固定。
