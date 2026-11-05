package excel

import (
	"image/color"
	"strconv"
)

var pieColors = []string{"4285F4", "EA4335", "FBBC04", "34A853", "FF6D01", "46BDC6", "7BAAF7", "F07B72", "AB47BC", "71C287", "FF994D", "7ED1D7", "8D6E63", "C0CA33", "EC407A", "90A4AE"}

func contrastFont(hex string) string {
	c := rgb(hex)
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	if 0.299*r+0.587*g+0.114*b > 160 {
		return "000000"
	}
	return "FFFFFF"
}

func rgb(hex string) color.RGBA {
	value, _ := strconv.ParseUint(hex, 16, 32)
	return color.RGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
}
