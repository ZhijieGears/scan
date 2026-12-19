// Package bild runs the median filter of github.com/anthonynsimon/bild v0.17.1.
package bild

import (
	"image"

	"github.com/anthonynsimon/bild/effect"
)

func Median(in any) any {
	m, _ := in.(*image.RGBA)
	return effect.Median(m, 1)
}
