package excel

import "strconv"

var pieColors = []string{"4285F4", "EA4335", "FBBC04", "34A853", "FF6D01", "46BDC6", "7BAAF7", "F07B72", "AB47BC", "71C287", "FF994D", "7ED1D7", "8D6E63", "C0CA33", "EC407A", "90A4AE"}

func contrastFont(hex string) string {
	value, _ := strconv.ParseUint(hex, 16, 32)
	r, g, b := float64(value>>16), float64(uint8(value>>8)), float64(uint8(value))
	if 0.299*r+0.587*g+0.114*b > 160 {
		return "000000"
	}
	return "FFFFFF"
}
