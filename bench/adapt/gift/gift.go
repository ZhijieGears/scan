// Package gift runs the median filter of github.com/disintegration/gift v1.2.1.
package gift

import (
	"image"

	"github.com/disintegration/gift"
)

func Median(in any) any {
	m, _ := in.(*image.RGBA)
	g := gift.New(gift.Median(3, false))
	out := image.NewRGBA(g.Bounds(m.Rect))
	g.Draw(out, m)
	return out
}
