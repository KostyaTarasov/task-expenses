package excel

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const topPieLabels = 3

func pieValues(expenses []line) []domain.Money {
	if len(expenses) <= topPieLabels+1 {
		values := make([]domain.Money, len(expenses))
		for i, expense := range expenses {
			values[i] = sum(expense.values)
		}
		return values
	}
	values := make([]domain.Money, 0, topPieLabels+1)
	var remaining domain.Money
	for i, expense := range expenses {
		if i < topPieLabels {
			values = append(values, sum(expense.values))
		} else {
			remaining += sum(expense.values)
		}
	}
	return append(values, remaining)
}

func piePNG(values []domain.Money, expenses []line, size int) ([]byte, error) {
	var total domain.Money
	for _, value := range values {
		total += value
	}
	if total <= 0 || size <= 0 {
		return nil, fmt.Errorf("invalid pie chart dimensions or values")
	}
	edges := make([]float64, len(values))
	var accumulated float64
	for i, value := range values {
		accumulated += float64(value) / float64(total) * 2 * math.Pi
		edges[i] = accumulated
	}
	bounds := append([]float64{0}, edges...)
	center := float64(size) / 2
	radius := float64(size)*0.36 - 4
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	point := func(px, py float64) (color.RGBA, bool) {
		dx, dy := px-center, py-center
		distance := math.Hypot(dx, dy)
		if distance > radius {
			return color.RGBA{}, false
		}
		angle := math.Atan2(dx, -dy)
		if angle < 0 {
			angle += 2 * math.Pi
		}
		if len(values) > 1 && separator(angle, distance, bounds, 2) {
			return color.RGBA{R: 255, G: 255, B: 255, A: 255}, true
		}
		slice := 0
		for slice < len(edges)-1 && angle > edges[slice] {
			slice++
		}
		colorIndex := slice
		if len(expenses) > topPieLabels+1 && slice == topPieLabels {
			return rgb("90A4AE"), true
		}
		if colorIndex >= len(pieColors) {
			colorIndex %= len(pieColors)
		}
		return rgb(pieColors[colorIndex]), true
	}
	const samples = 3
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			cx, cy := float64(x)+0.5, float64(y)+0.5
			distance := math.Hypot(cx-center, cy-center)
			angle := math.Atan2(cx-center, center-cy)
			if angle < 0 {
				angle += 2 * math.Pi
			}
			if math.Abs(distance-radius) > 2 && (len(values) < 2 || !separator(angle, distance, bounds, 4)) {
				if current, inside := point(cx, cy); inside {
					img.SetRGBA(x, y, current)
				}
				continue
			}
			var red, green, blue, alpha float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					current, inside := point(float64(x)+(float64(sx)+0.5)/samples, float64(y)+(float64(sy)+0.5)/samples)
					if inside {
						red += float64(current.R)
						green += float64(current.G)
						blue += float64(current.B)
						alpha += 255
					}
				}
			}
			if alpha == 0 {
				continue
			}
			coverage := alpha / 255
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(red / coverage),
				G: uint8(green / coverage),
				B: uint8(blue / coverage),
				A: uint8(alpha / (samples * samples)),
			})
		}
	}
	drawPieLabels(img, values, edges, total, center, radius)
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type pieLabel struct {
	index int
	side  int
	y     int
}

func drawPieLabels(img *image.RGBA, values []domain.Money, edges []float64, total domain.Money, center, radius float64) {
	count := len(values)
	if count > topPieLabels {
		count = topPieLabels
	}
	labels := make([]pieLabel, count)
	for i := 0; i < count; i++ {
		middle := (edges[i] + func() float64 {
			if i == 0 {
				return 0
			}
			return edges[i-1]
		}()) / 2
		labels[i] = pieLabel{
			index: i,
			side:  1,
			y:     int(center - math.Cos(middle)*(radius+35)),
		}
		if math.Sin(middle) < 0 {
			labels[i].side = -1
		}
	}
	for _, side := range []int{-1, 1} {
		var group []pieLabel
		for _, label := range labels {
			if label.side == side {
				group = append(group, label)
			}
		}
		sort.Slice(group, func(i, j int) bool { return group[i].y < group[j].y })
		for i := range group {
			minimum := 90 + i*46
			if group[i].y < minimum {
				group[i].y = minimum
			}
		}
		for i := len(group) - 1; i >= 0; i-- {
			maximum := img.Bounds().Dy() - 90 - (len(group)-1-i)*46
			if group[i].y > maximum {
				group[i].y = maximum
			}
		}
		for i := range labels {
			for _, adjusted := range group {
				if labels[i].index == adjusted.index {
					labels[i] = adjusted
				}
			}
		}
	}
	for _, label := range labels {
		middle := (edges[label.index] + func() float64 {
			if label.index == 0 {
				return 0
			}
			return edges[label.index-1]
		}()) / 2
		startX := int(center + math.Sin(middle)*radius)
		startY := int(center - math.Cos(middle)*radius)
		outerX := int(center + math.Sin(middle)*(radius+28))
		outerY := int(center - math.Cos(middle)*(radius+28))
		endX := img.Bounds().Dx() - 135
		if label.side < 0 {
			endX = 135
		}
		drawLine(img, startX, startY, outerX, outerY, color.RGBA{R: 90, G: 90, B: 90, A: 255})
		drawLine(img, outerX, outerY, endX, label.y, color.RGBA{R: 90, G: 90, B: 90, A: 255})
		percent := int(math.Round(float64(values[label.index]) / float64(total) * 100))
		text := fmt.Sprintf("%d%%", percent)
		textWidth := len(text)*18 - 3
		textX := endX + 8
		if label.side < 0 {
			textX = endX - textWidth - 8
		}
		drawBitmapText(img, textX, label.y-11, text, rgb(pieColors[label.index%len(pieColors)]), 3)
	}
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, value color.RGBA) {
	dx, dy := int(math.Abs(float64(x1-x0))), -int(math.Abs(float64(y1-y0)))
	stepX, stepY := -1, -1
	if x0 < x1 {
		stepX = 1
	}
	if y0 < y1 {
		stepY = 1
	}
	errorValue := dx + dy
	for {
		for py := -1; py <= 1; py++ {
			for px := -1; px <= 1; px++ {
				img.SetRGBA(x0+px, y0+py, value)
			}
		}
		if x0 == x1 && y0 == y1 {
			return
		}
		double := 2 * errorValue
		if double >= dy {
			errorValue += dy
			x0 += stepX
		}
		if double <= dx {
			errorValue += dx
			y0 += stepY
		}
	}
}

var bitmapGlyphs = map[rune][7]byte{
	'0': {14, 17, 19, 21, 25, 17, 14},
	'1': {4, 12, 4, 4, 4, 4, 14},
	'2': {14, 17, 1, 2, 4, 8, 31},
	'3': {30, 1, 1, 14, 1, 1, 30},
	'4': {2, 6, 10, 18, 31, 2, 2},
	'5': {31, 16, 16, 30, 1, 1, 30},
	'6': {14, 16, 16, 30, 17, 17, 14},
	'7': {31, 1, 2, 4, 8, 8, 8},
	'8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 1, 14},
	'%': {17, 2, 4, 8, 16, 17, 0},
}

func drawBitmapText(img *image.RGBA, x, y int, text string, value color.RGBA, scale int) {
	for _, character := range text {
		glyph, ok := bitmapGlyphs[character]
		if !ok {
			x += 6 * scale
			continue
		}
		for row, bits := range glyph {
			for column := 0; column < 5; column++ {
				if bits&(1<<(4-column)) == 0 {
					continue
				}
				for py := 0; py < scale; py++ {
					for px := 0; px < scale; px++ {
						img.SetRGBA(x+column*scale+px, y+row*scale+py, value)
					}
				}
			}
		}
		x += 6 * scale
	}
}

func separator(angle, distance float64, bounds []float64, width float64) bool {
	for _, edge := range bounds {
		gap := math.Abs(angle - edge)
		if gap > math.Pi {
			gap = 2*math.Pi - gap
		}
		if gap*distance < width {
			return true
		}
	}
	return false
}
