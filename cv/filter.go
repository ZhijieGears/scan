package cv

import (
	"context"
	"image"
	"math"
)

// Median filters each colour channel of m with the median of the square of side 2 r + 1 around each pixel, the
// image's edge pixels repeated outside it as OpenCV 4.13's medianBlur does (BORDER_REPLICATE), by the running histogram
// of Huang, Yang and Tang, "A fast two-dimensional median filtering algorithm", IEEE Transactions on Acoustics,
// Speech, and Signal Processing 27 (1979): the histogram slides along the row, one column in and one out, and the
// median moves from its last place by the counts of the levels below it.
func Median(ctx context.Context, m *image.RGBA, r int) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	var hist [3][256]uint32
	k := uint32(2*r + 1) //nolint:gosec // r is at most 5 (contract/openapi.yaml, DenoiseStep)
	half := k*k/2 + 1
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		hist = [3][256]uint32{}
		var med [3]int
		var lt [3]uint32
		col := func(x int, add bool) {
			x = min(w-1, max(0, x))
			for yy := y - r; yy <= y+r; yy++ {
				yc := min(h-1, max(0, yy))
				p := m.Pix[yc*m.Stride+4*x : yc*m.Stride+4*x+3]
				for c := range 3 {
					v := p[c]
					if add {
						hist[c][v]++
						if int(v) < med[c] {
							lt[c]++
						}
					} else {
						hist[c][v]--
						if int(v) < med[c] {
							lt[c]--
						}
					}
				}
			}
		}
		for x := -r; x < r; x++ {
			col(x, true)
		}
		o := out.Pix[y*out.Stride : y*out.Stride+4*w]
		for x := range w {
			col(x+r, true)
			if x > 0 {
				col(x-r-1, false)
			}
			for c := range 3 {
				hc := &hist[c]
				for lt[c] >= half {
					med[c]--
					lt[c] -= hc[med[c]]
				}
				for lt[c]+hc[med[c]] < half {
					lt[c] += hc[med[c]]
					med[c]++
				}
				o[4*x+c] = uint8(med[c]) //nolint:gosec // a level
			}
			o[4*x+3] = 0xFF
		}
	}
	return out, nil
}

// ycc converts between RGB and the full-range YCbCr of JFIF (ITU-T T.871 (2011), section 7), the luma being
// ITU-R BT.601's.
func ycc(r, g, b float64) (float64, float64, float64) {
	y := 0.299*r + 0.587*g + 0.114*b
	return y, -0.168736*r - 0.331264*g + 0.5*b + 128, 0.5*r - 0.418688*g - 0.081312*b + 128
}

func rgbOf(y, cb, cr float64) (uint8, uint8, uint8) {
	return clamp8(y + 1.402*(cr-128)), clamp8(y - 0.344136*(cb-128) - 0.714136*(cr-128)), clamp8(y + 1.772*(cb-128))
}

func mapLuma(ctx context.Context, dst, m *image.RGBA, lut func(x, y int, v uint8) float64) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := orNew(dst, w, h)
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		o := out.Pix[y*out.Stride : y*out.Stride+4*w]
		for x := range w {
			p := row[4*x : 4*x+3 : 4*x+3]
			if p[0] == p[1] && p[1] == p[2] {
				v := clamp8(lut(x, y, p[0]))
				o[4*x], o[4*x+1], o[4*x+2], o[4*x+3] = v, v, v, 0xFF
				continue
			}
			yy, cb, cr := ycc(float64(p[0]), float64(p[1]), float64(p[2]))
			o[4*x], o[4*x+1], o[4*x+2] = rgbOf(lut(x, y, clamp8(yy)), cb, cr)
			o[4*x+3] = 0xFF
		}
	}
	return out, nil
}

// Stretch, CLAHE and Background write into dst, which may be m itself (a page is processed in place to keep its
// memory at ./README.md's 上限、内存与时间), or a new image when dst is nil.
func Stretch(ctx context.Context, dst, m *image.RGBA, low, high float64) (*image.RGBA, error) {
	hist, err := lumaHistogram(ctx, m)
	if err != nil {
		return nil, err
	}
	lo, hi := float64(Percentile(&hist, low)), float64(Percentile(&hist, high))
	if hi <= lo {
		if dst == nil || dst == m {
			return m, nil
		}
		copy(dst.Pix, m.Pix)
		return dst, nil
	}
	return mapLuma(ctx, dst, m, func(_, _ int, v uint8) float64 { return (float64(v) - lo) * 255 / (hi - lo) })
}

func orNew(dst *image.RGBA, w, h int) *image.RGBA {
	if dst != nil {
		return dst
	}
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

func lumaHistogram(ctx context.Context, m *image.RGBA) ([256]int, error) {
	var hist [256]int
	w, h := m.Rect.Dx(), m.Rect.Dy()
	for y := range h {
		if err := check(ctx, y); err != nil {
			return hist, err
		}
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			hist[luma(row[4*x], row[4*x+1], row[4*x+2])]++
		}
	}
	return hist, nil
}

// CLAHE equalises the luma by tiles with clipped histograms (Zuiderveld, "Contrast limited adaptive histogram
// equalization", Graphics Gems IV (1994)): each tile's histogram is clipped at clip times its mean bin, the excess
// spread evenly over all bins, and a pixel's level is the bilinear blend of the mappings of the four tiles whose
// centres surround it (the nearest ones at the edges).
func CLAHE(ctx context.Context, dst, m *image.RGBA, tiles int, clip float64) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	tx, ty := min(tiles, w), min(tiles, h)
	luts := make([][256]float64, tx*ty)
	for j := range ty {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for i := range tx {
			x0, x1 := i*w/tx, (i+1)*w/tx
			y0, y1 := j*h/ty, (j+1)*h/ty
			var hist [256]float64
			for y := y0; y < y1; y++ {
				row := m.Pix[y*m.Stride+4*x0 : y*m.Stride+4*x1]
				for x := 0; x < len(row); x += 4 {
					hist[luma(row[x], row[x+1], row[x+2])]++
				}
			}
			n := float64((x1 - x0) * (y1 - y0))
			limit := math.Max(1, clip*n/256)
			excess := 0.0
			for v := range hist {
				if hist[v] > limit {
					excess += hist[v] - limit
					hist[v] = limit
				}
			}
			acc := 0.0
			lut := &luts[j*tx+i]
			for v := range hist {
				acc += hist[v] + excess/256
				lut[v] = acc * 255 / n
			}
		}
	}
	tw, th := float64(w)/float64(tx), float64(h)/float64(ty)
	return mapLuma(ctx, dst, m, func(x, y int, v uint8) float64 {
		fx := (float64(x)+0.5)/tw - 0.5
		fy := (float64(y)+0.5)/th - 0.5
		i0, j0 := int(math.Floor(fx)), int(math.Floor(fy))
		ax, ay := fx-float64(i0), fy-float64(j0)
		i1, j1 := min(tx-1, i0+1), min(ty-1, j0+1)
		i0, j0 = max(0, i0), max(0, j0)
		a, b := luts[j0*tx+i0][v], luts[j0*tx+i1][v]
		c, d := luts[j1*tx+i0][v], luts[j1*tx+i1][v]
		return (1-ay)*((1-ax)*a+ax*b) + ay*((1-ax)*c+ax*d)
	})
}

// slide replaces each value of a line of n values (at stride s from off) by the max or min over the 2 r + 1
// values around it inside the line, with the monotonic queue of Lemire, "Streaming maximum-minimum filter using
// no more than three comparisons per element" (2006).
func slide(p []uint8, off, n, s, r int, isMax bool, buf []uint8, q []int) {
	better := func(a, b uint8) bool {
		if isMax {
			return a >= b
		}
		return a <= b
	}
	for i := range n {
		buf[i] = p[off+i*s]
	}
	head, tail := 0, 0
	next := 0
	for i := range n {
		for ; next < n && next <= i+r; next++ {
			for tail > head && better(buf[next], buf[q[tail-1]]) {
				tail--
			}
			q[tail] = next
			tail++
		}
		for q[head] < i-r {
			head++
		}
		p[off+i*s] = buf[q[head]]
	}
}

func MinMax(g *Gray, r int, isMax bool) {
	n := max(g.W, g.H)
	buf := make([]uint8, n)
	q := make([]int, n)
	for y := range g.H {
		slide(g.Pix, y*g.W, g.W, 1, r, isMax, buf, q)
	}
	for x := range g.W {
		slide(g.Pix, x, g.H, g.W, r, isMax, buf, q)
	}
}

func BoxBlur(g *Gray, r int) {
	n := max(g.W, g.H)
	buf := make([]float64, n+1)
	line := func(off, cnt, s int) {
		buf[0] = 0
		for i := range cnt {
			buf[i+1] = buf[i] + float64(g.Pix[off+i*s])
		}
		for i := range cnt {
			a, b := max(0, i-r), min(cnt, i+r+1)
			g.Pix[off+i*s] = clamp8((buf[b] - buf[a]) / float64(b-a))
		}
	}
	for y := range g.H {
		line(y*g.W, g.W, 1)
	}
	for x := range g.W {
		line(x, g.H, g.W)
	}
}

// Background normalises m by its paper, channel by channel, as Leptonica 1.85.0's pixBackgroundNorm does
// (https://github.com/DanBloomberg/leptonica/blob/1.85.0/src/adaptmap.c): the paper is estimated on m scaled down
// by f, by a closing of side win/f (a max then a min filter) that removes ink narrower than win, smoothed by a box of
// the same side; each pixel is divided by the estimate at its place, read bilinearly, and scaled to 255.
func Background(ctx context.Context, dst, m *image.RGBA, win int) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	f := min(8, max(1, win/15))
	small, err := ShrinkRGBA(ctx, m, f)
	if err != nil {
		return nil, err
	}
	sw, sh := small.Rect.Dx(), small.Rect.Dy()
	r := max(1, win/f/2)
	var est [3]*Gray
	for c := range 3 {
		g := NewGray(sw, sh)
		for y := range sh {
			for x := range sw {
				g.Pix[y*sw+x] = small.Pix[y*small.Stride+4*x+c]
			}
		}
		MinMax(g, r, true)
		MinMax(g, r, false)
		BoxBlur(g, r)
		est[c] = g
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := orNew(dst, w, h)
	ff := float64(f)
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		sy := (float64(y)+0.5)/ff - 0.5
		y0 := int(math.Floor(sy))
		ay := sy - float64(y0)
		y1 := min(sh-1, y0+1)
		y0 = max(0, min(sh-1, y0))
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		o := out.Pix[y*out.Stride : y*out.Stride+4*w]
		for x := range w {
			sx := (float64(x)+0.5)/ff - 0.5
			x0 := int(math.Floor(sx))
			ax := sx - float64(x0)
			x1 := min(sw-1, x0+1)
			x0 = max(0, min(sw-1, x0))
			for c := range 3 {
				e := est[c].Pix
				b := (1-ay)*((1-ax)*float64(e[y0*sw+x0])+ax*float64(e[y0*sw+x1])) +
					ay*((1-ax)*float64(e[y1*sw+x0])+ax*float64(e[y1*sw+x1]))
				o[4*x+c] = clamp8(float64(row[4*x+c]) * 255 / math.Max(b, 1))
			}
			o[4*x+3] = 0xFF
		}
	}
	return out, nil
}
