package excel

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

const pieSize = 480

func piePNG(values []float64, size int) ([]byte, error) {
	var total float64
	for _, value := range values {
		total += value
	}
	edges := make([]float64, len(values))
	var accumulated float64
	for i, value := range values {
		accumulated += value / total * 2 * math.Pi
		edges[i] = accumulated
	}
	bounds := append([]float64{0}, edges...)
	const samples = 3
	radius := float64(size)/2 - 4
	center := float64(size) / 2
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
		return rgb(pieColors[slice%len(pieColors)]), true
	}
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
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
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
