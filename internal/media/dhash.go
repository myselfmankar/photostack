package media

import (
	"fmt"
	"image"

	"golang.org/x/image/draw"
)

// DHash is a 64-bit difference hash: shrink to 9x8 grayscale and compare each
// pixel with its right neighbour. Resized or re-encoded copies of a photo get
// the same hash; that's what duplicate detection groups on.
func DHash(img image.Image) string {
	small := image.NewGray(image.Rect(0, 0, 9, 8))
	draw.CatmullRom.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)

	var bits uint64
	for y := range 8 {
		for x := range 8 {
			bits <<= 1
			if small.GrayAt(x, y).Y > small.GrayAt(x+1, y).Y {
				bits |= 1
			}
		}
	}
	return fmt.Sprintf("%016x", bits)
}
