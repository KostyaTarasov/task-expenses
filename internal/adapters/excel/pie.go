package excel

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
)

const pieSize = 720

var pieColors = []string{"4285F4", "EA4335", "FBBC04", "34A853", "FF6D01", "46BDC6", "7BAAF7", "F07B72", "AB47BC", "71C287", "FF994D", "7ED1D7", "8D6E63", "C0CA33", "EC407A", "90A4AE"}

func contrastFont(hex string) string {
	c := rgb(hex)
	if 0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B) > 160 {
		return "000000"
	}
	return "FFFFFF"
}

func rgb(hex string) color.RGBA {
	value, _ := strconv.ParseUint(hex, 16, 32)
	return color.RGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
}

func piePNG(values []float64, size int) ([]byte, error) {
	var total float64
	for _, v := range values {
		total += v
	}
	edges := make([]float64, len(values))
	var acc float64
	for i, v := range values {
		acc += v / total * 2 * math.Pi
		edges[i] = acc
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
				if c, inside := point(cx, cy); inside {
					img.SetRGBA(x, y, c)
				}
				continue
			}
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					if c, inside := point(float64(x)+(float64(sx)+0.5)/samples, float64(y)+(float64(sy)+0.5)/samples); inside {
						r, g, b, a = r+float64(c.R), g+float64(c.G), b+float64(c.B), a+255
					}
				}
			}
			if a == 0 {
				continue
			}
			coverage := a / 255
			img.SetRGBA(x, y, color.RGBA{R: uint8(r / coverage), G: uint8(g / coverage), B: uint8(b / coverage), A: uint8(a / (samples * samples))})
		}
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&out, img); err != nil {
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
