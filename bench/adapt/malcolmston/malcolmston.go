// Package malcolmston runs github.com/malcolmston/opencv v0.8.0, a pure Go port of parts of OpenCV.
package malcolmston

import (
	"image"
	"math"

	cv "github.com/malcolmston/opencv"

	"github.com/ZhijieGears/scan/bench/kit"
)

func Median(in any) any {
	m, _ := in.(*image.RGBA)
	return cv.MedianBlur(cv.FromImage(m), 3).ToImage()
}

// Rectify rounds the corners to whole pixels: GetPerspectiveTransform of malcolmston/opencv v0.8.0 takes integer
// points.
func Rectify(in any) any {
	w, _ := in.(kit.Warp)
	var src, dst [4]cv.Point
	for i, p := range w.Q {
		src[i] = cv.Point{X: int(math.Round(p.X)), Y: int(math.Round(p.Y))}
	}
	dst = [4]cv.Point{{X: 0, Y: 0}, {X: w.W, Y: 0}, {X: w.W, Y: w.H}, {X: 0, Y: w.H}}
	return cv.WarpPerspective(cv.FromImage(w.M), cv.GetPerspectiveTransform(src, dst), w.W, w.H, cv.InterLinear).ToImage()
}
