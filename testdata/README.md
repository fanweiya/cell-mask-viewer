# 测试样本

这些文件保留 AIsoftware2 真实分析结果的原始字节，供 TIFF 读取、实例渲染和画布交互测试使用。

| 文件 | 来源 | 内容 |
| --- | --- | --- |
| single-page-mask.tif | cellsegments/result/test_70472/B2_13_source_BF_mask_multimasks.tif | 3200×2176、uint16、1056 个实例 |
| cropped-masks.tif | blue_foci/result/A1_13_output_BF_multimasks.tif | 19 页 uint8 裁剪掩码 |
| organoid-masks.tif | common_organoid/result/C2_01_06_05_multimasks.tif | 40 页 uint8 裁剪掩码，包含 shape 元数据 |

测试直接读取相对路径；缺少样本会导致测试失败。
