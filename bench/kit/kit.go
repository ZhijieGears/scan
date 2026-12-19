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

func Want(c map[string]any) map[string]any {
	pages, _ := c["pages"].([]any)
	if len(pages) == 0 {
		return nil
	}
	p, _ := pages[0].(map[string]any)
	return p
}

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
		big := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.BiLinear.Scale(big, big.Rect, r, r.Bounds(), draw.Src, nil)
		r = big
		min -= loose
	}
	v, err := scancheck.Metric(metric, got, r)
	return err == nil && v >= min
}

func RGBAOfGray(g *cv.Gray) *image.RGBA { return cv.RGBAOf(g) }

type Skew struct {
	Angle float64
	Lines string
}

type Page struct {
	Found   bool
	Corners cv.Quad
}

type Warp struct {
	M    *image.RGBA
	Q    cv.Quad
	W, H int
}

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
