<div align="center">

<img src="resources/icon.png" width="96" height="96" alt="CellMaskViewer">

# CellMaskViewer

**在显微原图上检查细胞分割掩码**<br>
逐个查看重叠细胞的轮廓，测量面积、外接矩形与质心。

[![最新版本](https://img.shields.io/github/v/release/fanweiya/cell-mask-viewer?color=2563eb)](https://github.com/fanweiya/cell-mask-viewer/releases/latest)
[![下载量](https://img.shields.io/github/downloads/fanweiya/cell-mask-viewer/total)](https://github.com/fanweiya/cell-mask-viewer/releases)
[![收藏数](https://img.shields.io/github/stars/fanweiya/cell-mask-viewer?style=flat)](https://github.com/fanweiya/cell-mask-viewer/stargazers)
[![CI](https://img.shields.io/github/actions/workflow/status/fanweiya/cell-mask-viewer/ci.yml?branch=main&label=CI)](https://github.com/fanweiya/cell-mask-viewer/actions/workflows/ci.yml)
<br>
[![Windows x64](https://img.shields.io/badge/Windows-x64-0078D4)](https://github.com/fanweiya/cell-mask-viewer/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/fanweiya/cell-mask-viewer?logo=go&logoColor=white)](go.mod)
[![许可证](https://img.shields.io/badge/license-MIT-15803d)](LICENSE)

[English](README.md) · **简体中文** &nbsp; | &nbsp; [下载 Windows 版](https://github.com/fanweiya/cell-mask-viewer/releases/latest/download/CellMaskViewer.exe) · [示例文件](testdata/) · [更新日志](CHANGELOG.md)

</div>

## 用重叠细胞样本试用

1. 在 Windows x64 上直接运行 **CellMaskViewer.exe**，无需另装运行环境。
2. 下载[示例掩码](testdata/overlap/b6_mask.tif)和[配套原图](testdata/overlap/labelme/b6.jpg)。把 JPG 放在 TIFF 同级目录或其 `labelme` 子目录中。
3. 将 TIFF 拖入窗口。按 **B** 切换原图显示，按 **M** 切换掩码显示。
4. 将鼠标移到重叠区域，查看该位置的所有实例编号。重复单击同一位置，逐个选择细胞，比较面积、外接矩形和质心。

这份[测试样本](testdata/README.zh-CN.md)包含 102 个实例。每页 TIFF 保存一个独立掩码，被其他细胞遮挡的实例仍然可以选中和测量。

## 自动匹配原图

程序依次在掩码所在目录、`labelme` 子目录、上级目录查找原图。对于明场和荧光计数掩码，程序同时核对视野编号与通道。

| 掩码 | 优先查找 | 其次查找 |
| --- | --- | --- |
| `B2_02_count_FL1_multimasks.tif` | `B2_02_source_FL1.jpg` | `B2_02_source_FL1_src.jpg` |
| `B2_02_count_BF_mask.tif` | `B2_02_source_BF.jpg` | `B2_02_source_BF_src.jpg` |

其他掩码按照去除掩码后缀的文件名匹配。找不到原图时只显示掩码。可以拖入 JPG、PNG，或通过「底图」手动加载原图。原图尺寸决定画布大小，必须能够容纳所有掩码及其原始坐标。

## 查看与导出

| 操作 | 功能 |
| --- | --- |
| 单击左键 / Esc | 选择细胞或取消选择 |
| 上一个 / 下一个 | 按编号切换实例，并将目标移至画布中央 |
| 左键或中键拖动 | 平移图像，图片小于窗口时也能移动 |
| 鼠标滚轮 / 0 | 围绕指针缩放或恢复完整视野 |
| B / M | 独立切换底图和掩码，保留缩放与选中状态 |
| 只显示轮廓 / 半透明填充 / 填充加轮廓 | 选择轮廓、填充或两者同时显示 |
| 打乱调色板 | 重新分配颜色，区分颜色接近的相邻细胞 |

编号 0 的背景完全透明。程序按黄金分割比例分配色相，可调整填充透明度，并选择 1 或 2 像素的轮廓宽度。测量面板显示实例编号、像素面积、外接矩形、宽度、高度和质心坐标。导出的 PNG 按原始分辨率保留当前可见图层，选中高亮与定位框只在界面显示。

## TIFF 格式

| 文件结构 | 读取方式 |
| --- | --- |
| 单页 `uint16` 或 `uint32` 标签图 | 像素值表示实例编号，按图中保存的标签计算各项测量值 |
| 多页 `uint8` 局部掩码，每页一个实例 | 从 TIFF 标签 270（`ImageDescription`）读取裁剪范围和可选的 `image_shape`，保留每个实例的原始轮廓和面积 |

画布超过 16,777,216 像素时，程序按行保存连续前景区间，仅绘制可见区域和少量平移缓冲。单页标签图逐行解压，大尺寸 PNG 分段导出。

## 更新与构建

关闭窗口后，程序保留在系统托盘。托盘菜单可以重新打开窗口、切换显示模式、检查更新或退出。更新时会校验文件大小和 Ed25519 签名。也可以从 [Releases](https://github.com/fanweiya/cell-mask-viewer/releases) 手动下载。

在 Windows x64 上安装 [go.mod](go.mod) 指定的 Go 版本。测试使用 [testdata](testdata/) 中的图像。

```powershell
go test -count=1 ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o CellMaskViewer.exe .
```

[main.go](main.go) 管理 MyGo 窗口，[tiff_reader.go](tiff_reader.go) 读取掩码，[color_lut.go](color_lut.go) 绘制颜色和轮廓。本地构建无需私钥。推送与版本号匹配的标签后，[发布流程](.github/workflows/release.yml) 仅在签名步骤读取 `update-signing` 环境中的项目专用 Ed25519 私钥，签署更新清单和完整包，自动发布到 GitHub Releases。

检查更新和下载完整包时优先直连 GitHub Releases。下载或验证失败时，依次通过 gh-proxy.com 和 gh-proxy.org 读取同一份公开文件。程序会验证清单签名，并在安装前校验完整包。旧版通过原地址获取过渡更新，安装后重启即可。

## 许可证

[MIT](LICENSE)
