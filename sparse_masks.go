package main

import (
	"image"
	"slices"
	"sort"
)

const densePixelLimit = 16 * 1024 * 1024
const spatialTileSize = 512

// maskRun 保存一行中数值相同的连续前景，坐标相对于实例包围框。
type maskRun struct {
	Y, X0, X1 int32
	Value     byte
}

type maskIndex struct {
	tiles map[image.Point][]int
	large []int
}

func (instance InstanceMask) PixelAt(x, y int) byte {
	x -= instance.X
	y -= instance.Y
	if x < 0 || y < 0 || x >= instance.Width || y >= instance.Height {
		return 0
	}
	if instance.Pixels != nil {
		return instance.Pixels[y*instance.Width+x]
	}
	i := sort.Search(len(instance.Runs), func(i int) bool {
		r := instance.Runs[i]
		return int(r.Y) > y || int(r.Y) == y && int(r.X1) > x
	})
	if i < len(instance.Runs) {
		r := instance.Runs[i]
		if int(r.Y) == y && int(r.X0) <= x {
			return r.Value
		}
	}
	return 0
}

func (instance InstanceMask) Bounds() image.Rectangle {
	return image.Rect(instance.X, instance.Y, instance.X+instance.Width, instance.Y+instance.Height)
}

func (instance *InstanceMask) compact() {
	if instance.Pixels == nil {
		return
	}
	for y := 0; y < instance.Height; y++ {
		row := instance.Pixels[y*instance.Width : (y+1)*instance.Width]
		for x := 0; x < len(row); {
			v, start := row[x], x
			x++
			for x < len(row) && row[x] == v {
				x++
			}
			if v != 0 {
				instance.Runs = append(instance.Runs, maskRun{int32(y), int32(start), int32(x), v})
			}
		}
	}
	instance.Pixels = nil
}

func (m *InstanceMap) makeSparse() {
	m.Sparse = true
	m.Labels = nil
	for i := range m.Instances {
		m.Instances[i].compact()
	}
	m.buildIndex()
	m.metrics = computeMaskMetrics(m.Instances)
}

func (m *InstanceMap) buildIndex() {
	index := &maskIndex{tiles: make(map[image.Point][]int)}
	for i, instance := range m.Instances {
		b := instance.Bounds()
		x0, y0 := b.Min.X/spatialTileSize, b.Min.Y/spatialTileSize
		x1, y1 := (b.Max.X-1)/spatialTileSize, (b.Max.Y-1)/spatialTileSize
		if (x1-x0+1)*(y1-y0+1) > 256 {
			index.large = append(index.large, i)
			continue
		}
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				key := image.Pt(x, y)
				index.tiles[key] = append(index.tiles[key], i)
			}
		}
	}
	m.index = index
}

func (m *InstanceMap) instancesIn(rect image.Rectangle) []int {
	rect = rect.Intersect(image.Rect(0, 0, m.Width, m.Height))
	if rect.Empty() {
		return nil
	}
	x0, y0 := rect.Min.X/spatialTileSize, rect.Min.Y/spatialTileSize
	x1, y1 := (rect.Max.X-1)/spatialTileSize, (rect.Max.Y-1)/spatialTileSize
	var result []int
	if m.index == nil || (x1-x0+1)*(y1-y0+1) > len(m.Instances) {
		for i, instance := range m.Instances {
			if instance.Bounds().Overlaps(rect) {
				result = append(result, i)
			}
		}
		return result
	}
	seen := make(map[int]bool)
	add := func(i int) {
		if !seen[i] && m.Instances[i].Bounds().Overlaps(rect) {
			seen[i] = true
			result = append(result, i)
		}
	}
	for _, i := range m.index.large {
		add(i)
	}
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			for _, i := range m.index.tiles[image.Pt(x, y)] {
				add(i)
			}
		}
	}
	slices.Sort(result)
	return result
}

func (m *InstanceMap) LabelAt(x, y int) uint32 {
	if x < 0 || y < 0 || x >= m.Width || y >= m.Height {
		return 0
	}
	if m.Labels != nil {
		return m.Labels[y*m.Width+x]
	}
	indices := m.instancesIn(image.Rect(x, y, x+1, y+1))
	for i := len(indices) - 1; i >= 0; i-- {
		instance := m.Instances[indices[i]]
		if instance.Contains(x, y) {
			return instance.ID
		}
	}
	return 0
}
