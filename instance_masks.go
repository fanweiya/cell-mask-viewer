package main

import (
	"image"
	"slices"
)

// InstanceMask 保存单个实例的原始裁剪页面及原图坐标。
type InstanceMask struct {
	ID            uint32
	X, Y          int
	Width, Height int
	Pixels        []byte
	Runs          []maskRun
}

func (instance InstanceMask) Contains(x, y int) bool {
	return instance.PixelAt(x, y) > 0
}

func (instance InstanceMask) IsEdge(x, y, strokeWidth int) bool {
	if !instance.Contains(x, y) {
		return false
	}
	if !instance.Contains(x-1, y) || !instance.Contains(x+1, y) || !instance.Contains(x, y-1) || !instance.Contains(x, y+1) {
		return true
	}
	return strokeWidth > 1 && (!instance.Contains(x-2, y) || !instance.Contains(x+2, y) ||
		!instance.Contains(x, y-2) || !instance.Contains(x, y+2) ||
		!instance.Contains(x-1, y-1) || !instance.Contains(x-1, y+1) ||
		!instance.Contains(x+1, y-1) || !instance.Contains(x+1, y+1))
}

// InstanceIDsAt 返回实际覆盖该原图像素的全部实例编号。
func InstanceIDsAt(m *InstanceMap, x, y int) []uint32 {
	if m == nil || x < 0 || y < 0 || x >= m.Width || y >= m.Height {
		return nil
	}
	if len(m.Instances) == 0 {
		if id := m.LabelAt(x, y); id != 0 {
			return []uint32{id}
		}
		return nil
	}
	var ids []uint32
	for _, i := range m.instancesIn(image.Rect(x, y, x+1, y+1)) {
		instance := m.Instances[i]
		if instance.Contains(x, y) {
			ids = append(ids, instance.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func computeMaskMetrics(instances []InstanceMask) map[uint32]*CellMetrics {
	metrics := make(map[uint32]*CellMetrics, len(instances))
	for _, instance := range instances {
		var cell *CellMetrics
		var sumX, sumY int64
		if instance.Pixels == nil {
			for _, r := range instance.Runs {
				x0, x1, y := int(r.X0)+instance.X, int(r.X1)+instance.X, int(r.Y)+instance.Y
				if cell == nil {
					cell = &CellMetrics{ID: instance.ID, MinX: x0, MinY: y, MaxX: x1 - 1, MaxY: y}
				}
				n := x1 - x0
				cell.Area += n
				cell.MinX, cell.MaxX = min(cell.MinX, x0), max(cell.MaxX, x1-1)
				cell.MinY, cell.MaxY = min(cell.MinY, y), max(cell.MaxY, y)
				sumX += int64(x0+x1-1) * int64(n) / 2
				sumY += int64(y) * int64(n)
			}
			if cell != nil {
				cell.CentroidX = float64(sumX) / float64(cell.Area)
				cell.CentroidY = float64(sumY) / float64(cell.Area)
				metrics[instance.ID] = cell
			}
			continue
		}
		for row := 0; row < instance.Height; row++ {
			for column := 0; column < instance.Width; column++ {
				if instance.Pixels[row*instance.Width+column] == 0 {
					continue
				}
				x, y := instance.X+column, instance.Y+row
				if cell == nil {
					cell = &CellMetrics{ID: instance.ID, MinX: x, MinY: y, MaxX: x, MaxY: y}
				}
				cell.Area++
				cell.MinX, cell.MinY = min(cell.MinX, x), min(cell.MinY, y)
				cell.MaxX, cell.MaxY = max(cell.MaxX, x), max(cell.MaxY, y)
				sumX += int64(x)
				sumY += int64(y)
			}
		}
		if cell != nil {
			cell.CentroidX = float64(sumX) / float64(cell.Area)
			cell.CentroidY = float64(sumY) / float64(cell.Area)
			metrics[instance.ID] = cell
		}
	}
	return metrics
}
