// Package kit reads the bench's cases: the image of a case, its parameters and its expected page, and checks a
// candidate's result against them (README.md, 候选与选择).
package kit

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"

	"golang.org/x/image/draw"

	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/scancheck"
)

// Image is the case's image: the scaled-up pixels of a large input, or its value decoded as the Gear decodes.
func Image(c map[string]any) *image.RGBA {
	if m, ok := c["pixels"].(*image.RGBA); ok {
		return m
	}
	b, err := base64.StdEncoding.DecodeString(fmt.Sprint(c["value"]))
	if err != nil {
		panic(err)
	}
	m, err := scancheck.Decode(b)
	if err != nil {
		panic(err)
	}
	return m
}

func Gray(m *image.RGBA) *cv.Gray {
	g, err := cv.GrayOf(context.Background(), m)
	if err != nil {
		panic(err)
	}
	return g
}

func Params(c map[string]any) map[string]any {
	p, _ := c["params"].(map[string]any)
	return p
}

func Sub(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

// Want is the expected first page of the case.
func Want(c map[string]any) map[string]any {
	pages, _ := c["pages"].([]any)
	if len(pages) == 0 {
		return nil
	}
	p, _ := pages[0].(map[string]any)
	return p
}

// Factor is how much a large input was scaled up, 1 for a case as it is.
func Factor(c map[string]any) float64 {
	if f, ok := c["factor"].(float64); ok {
		return f
	}
	return 1
}

func Num(m map[string]any, k string, def float64) float64 {
	if v, ok := scancheck.Num(m[k]); ok {
		return v
	}
	return def
}

func Near(got float64, spec any, scale float64) bool {
	s, _ := spec.(map[string]any)
	n, _ := scancheck.Num(s["near"])
	d, _ := scancheck.Num(s["within"])
	return math.Abs(got-n*scale) <= d*scale+1e-9
}

// ImageOK compares a result image with the reference of the case's image check, by its metric; a large input is
// compared at the reference's size with the threshold lowered by loose (in the metric's unit), and exact becomes a
// check of the size.
func ImageOK(got image.Image, c map[string]any, loose float64) bool {
	spec := Sub(Want(c), "image")
	ref, ok := spec["ref"].(string)
	if !ok {
		return got != nil
	}
	rb, _ := base64.StdEncoding.DecodeString(ref)
	r, err := png.Decode(bytes.NewReader(rb))
	if err != nil {
		return false
	}
	metric := fmt.Sprint(spec["metric"])
	min, _ := scancheck.Num(spec["min"])
	if Factor(c) != 1 {
		b := got.Bounds()
		if metric == "exact" {
			return math.Abs(float64(b.Dx())-Factor(c)*float64(r.Bounds().Dx())) <= Factor(c)+1
		}
		// The reference scaled up as the input was, so that the steps that work pixel by pixel give it again.
		big := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.BiLinear.Scale(big, big.Rect, r, r.Bounds(), draw.Src, nil)
		r = big
		min -= loose
	}
	v, err := scancheck.Metric(metric, got, r)
	return err == nil && v >= min
}

// RGBAOfGray is the RGBA image of an 8-bit gray plane.
func RGBAOfGray(g *cv.Gray) *image.RGBA { return cv.RGBAOf(g) }

// Skew is a measured skew: the angle in degrees, counter-clockwise, and which way the lines run ("" when the
// candidate does not say).
type Skew struct {
	Angle float64
	Lines string
}

// Page is a found page: its corners in the image's pixels.
type Page struct {
	Found   bool
	Corners cv.Quad
}

// Warp is a perspective correction to do: the image, the corners and the rectangle's size the case expects.
type Warp struct {
	M    *image.RGBA
	Q    cv.Quad
	W, H int
}

// WarpOf reads the corners of the case's crop step and the size of its expected image, scaled for a large input.
func WarpOf(c map[string]any) Warp {
	f := Factor(c)
	crop := Sub(Params(c), "crop")
	pts, _ := crop["corners"].([]any)
	var q cv.Quad
	for i, p := range pts {
		pm, _ := p.(map[string]any)
		q[i] = cv.Point{X: Num(pm, "x", 0) * f, Y: Num(pm, "y", 0) * f}
	}
	spec := Sub(Want(c), "image")
	return Warp{M: Image(c), Q: q, W: int(math.Round(size(spec["width"]) * f)), H: int(math.Round(size(spec["height"]) * f))}
}

func size(spec any) float64 {
	s, _ := spec.(map[string]any)
	if v, ok := scancheck.Num(s["near"]); ok {
		return v
	}
	v, _ := scancheck.Num(s["min"])
	return v
}

// Bin is a binarisation to do: the gray page, the method and its window and k as the case gives them or the
// Gear's defaults.
type Bin struct {
	G      *cv.Gray
	Method string
	Win    int
	K      float64
}

func BinOf(c map[string]any) Bin {
	m := Image(c)
	g := Gray(m)
	b := Sub(Params(c), "binarize")
	method, _ := b["method"].(string)
	if method == "" {
		method = "sauvola"
	}
	k := 0.2
	if method == "wolf" {
		k = 0.5
	}
	return Bin{G: g, Method: method, Win: int(Num(b, "window", float64(cv.Window(g.W, g.H, 2)))) | 1, K: Num(b, "k", k)}
}
