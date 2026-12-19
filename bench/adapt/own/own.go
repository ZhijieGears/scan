// Package own runs the Gear's own implementation (package cv) on the bench's cases, as ops does.
package own

import (
	"context"
	"image"
	"math"

	"github.com/ZhijieGears/scan/bench/kit"
	"github.com/ZhijieGears/scan/cv"
)

var bg = context.Background()

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func PrepareImage(c map[string]any) any { return kit.Image(c) }

func Deskew(in any) any {
	m, _ := in.(*image.RGBA)
	small := must(cv.ShrinkRGBA(bg, m, cv.Factor(m.Rect.Dx(), m.Rect.Dy(), 1600)))
	s := must(cv.FindSkew(bg, must(cv.GrayOf(bg, small)), 45))
	lines := "horizontal"
	if s.Vertical {
		lines = "vertical"
	}
	return kit.Skew{Angle: s.Angle, Lines: lines}
}

func PrepareWarp(c map[string]any) any { return kit.WarpOf(c) }

func Rectify(in any) any {
	w, _ := in.(kit.Warp)
	rw, rh := cv.RectSize(w.Q, w.M.Rect.Dx(), w.M.Rect.Dy())
	return must(cv.Rectify(bg, w.M, w.Q, rw, rh, cv.White))
}

func Median(in any) any {
	m, _ := in.(*image.RGBA)
	return must(cv.Median(bg, m, 1))
}

type enhance struct {
	m     *image.RGBA
	clahe bool
}

func PrepareEnhance(c map[string]any) any {
	e := kit.Sub(kit.Params(c), "enhance")
	return enhance{m: kit.Image(c), clahe: e["method"] == "clahe"}
}

func Enhance(in any) any {
	e, _ := in.(enhance)
	if e.clahe {
		return must(cv.CLAHE(bg, nil, e.m, 8, 2))
	}
	return must(cv.Stretch(bg, nil, e.m, 1, 99))
}

func PrepareBin(c map[string]any) any { return kit.BinOf(c) }

func Binarize(in any) any {
	b, _ := in.(kit.Bin)
	switch b.Method {
	case "otsu":
		h := b.G.Histogram()
		return cv.Threshold(b.G, cv.Otsu(&h))
	case "wolf":
		return must(cv.Wolf(bg, b.G, b.Win, b.K))
	}
	return must(cv.Sauvola(bg, b.G, b.Win, b.K))
}

func Background(in any) any {
	m, _ := in.(*image.RGBA)
	win := max(15, int(math.Round(0.04*float64(min(m.Rect.Dx(), m.Rect.Dy())))))
	return must(cv.Background(bg, nil, m, win))
}

func FindPage(in any) any {
	m, _ := in.(*image.RGBA)
	p := must(cv.FindPage(bg, m, 0.5))
	return kit.Page{Found: p.Found, Corners: p.Corners}
}

// PrepareBlur is the gray page at the scale the blur is measured at (ops: at most 2000 pixels on the longer side).
func PrepareBlur(c map[string]any) any {
	m := kit.Image(c)
	return must(cv.Shrink(bg, kit.Gray(m), cv.Factor(m.Rect.Dx(), m.Rect.Dy(), 2000)))
}

func Blur(in any) any {
	g, _ := in.(*cv.Gray)
	return cv.BlurEffect(g)
}
