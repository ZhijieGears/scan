package cv

import (
	"context"
	"encoding/binary"
	"image"
	"math"
)

// Median filters each colour channel of m with the median of the square of side 2 r + 1 around each pixel, the
// image's edge pixels repeated outside it as OpenCV 5.1's medianBlur does (BORDER_REPLICATE). The 3 by 3 square,
// the default, takes the median of the column-sorted triples (Paeth, "Median finding on a 3x3 grid", Graphics Gems
// (1990)); larger ones use the running histogram of Huang, Yang and Tang, "A fast two-dimensional median filtering
// algorithm", IEEE Transactions on Acoustics, Speech, and Signal Processing 27 (1979): the histogram slides along the
// row, one column in and one out, and the median moves from its last place by the counts of the levels below it.
func Median(ctx context.Context, m *image.RGBA, r int) (*image.RGBA, error) {
	if r == 1 {
		return median3(ctx, m)
	}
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

// median3 sorts each column of three pixels once per row (lo, mid, hi per channel, the edge columns repeated) and
// takes the median of nine as med3(max of the los, med3 of the mids, min of the his) (Paeth (1990)). It works on
// eight bytes at once (two pixels), with the byte-wise unsigned comparison of Warren, Hacker's Delight, 2nd ed.
// (2012), section 2-18.
func median3(ctx context.Context, m *image.RGBA) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	n := 4 * w
	lo := make([]uint8, n+16)
	mid := make([]uint8, n+16)
	hi := make([]uint8, n+16)
	row := func(y int) []uint8 { return m.Pix[min(h-1, max(0, y))*m.Stride:][:n] }
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		a, b, c := row(y-1), row(y), row(y+1)
		i := 0
		for ; i+8 <= n; i += 8 {
			p, q, r := sort8(word(a, i), word(b, i), word(c, i))
			put(lo, 4+i, p)
			put(mid, 4+i, q)
			put(hi, 4+i, r)
		}
		for ; i < n; i++ {
			p, q, r := a[i], b[i], c[i]
			lo[4+i], hi[4+i], mid[4+i] = min(p, q, r), max(p, q, r), max(min(p, q), min(max(p, q), r))
		}
		copy(lo[:4], lo[4:8])
		copy(mid[:4], mid[4:8])
		copy(hi[:4], hi[4:8])
		copy(lo[n+4:n+8], lo[n:n+4])
		copy(mid[n+4:n+8], mid[n:n+4])
		copy(hi[n+4:n+8], hi[n:n+4])
		o := out.Pix[y*out.Stride:][:n]
		const alpha = 0xFF000000FF000000
		i = 0
		for ; i+8 <= n; i += 8 {
			l := max8(max8(word(lo, i), word(lo, i+4)), word(lo, i+8))
			md := mid8(word(mid, i), word(mid, i+4), word(mid, i+8))
			hh := min8(min8(word(hi, i), word(hi, i+4)), word(hi, i+8))
			put(o, i, mid8(l, md, hh)|alpha)
		}
		for ; i < n; i++ {
			l := max(lo[i], lo[i+4], lo[i+8])
			md := max(min(mid[i], mid[i+4]), min(max(mid[i], mid[i+4]), mid[i+8]))
			hh := min(hi[i], hi[i+4], hi[i+8])
			o[i] = max(min(l, md), min(max(l, md), hh))
			if i%4 == 3 {
				o[i] = 0xFF
			}
		}
	}
	return out, nil
}

func word(b []uint8, i int) uint64 { return binary.LittleEndian.Uint64(b[i:]) }

func put(b []uint8, i int, v uint64) { binary.LittleEndian.PutUint64(b[i:], v) }

// ge8 has 0xFF in each byte where a's byte is at least b's, unsigned (Warren (2012), section 2-18).
func ge8(a, b uint64) uint64 {
	const high = 0x8080808080808080
	d := (a | high) - (b &^ high)
	t := ((a &^ b) | (^(a ^ b) & d)) & high
	return (t >> 7) * 0xFF
}

func max8(a, b uint64) uint64 {
	m := ge8(a, b)
	return a&m | b&^m
}

func min8(a, b uint64) uint64 {
	m := ge8(a, b)
	return b&m | a&^m
}

func minmax8(a, b uint64) (uint64, uint64) {
	m := ge8(a, b)
	return b&m | a&^m, a&m | b&^m
}

func sort8(a, b, c uint64) (uint64, uint64, uint64) {
	a, b = minmax8(a, b)
	b, c = minmax8(b, c)
	a, b = minmax8(a, b)
	return a, b, c
}

func mid8(a, b, c uint64) uint64 {
	l, h := minmax8(a, b)
	return max8(l, min8(h, c))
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

func mapLuma(ctx context.Context, dst, m *image.RGBA, rowMap func(y int, luma, out []uint8)) (*image.RGBA, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := orNew(dst, w, h)
	lum := make([]uint8, w)
	mapped := make([]uint8, w)
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			lum[x] = luma(row[4*x], row[4*x+1], row[4*x+2])
		}
		rowMap(y, lum, mapped)
		o := out.Pix[y*out.Stride : y*out.Stride+4*w]
		for x := range w {
			p := row[4*x : 4*x+3 : 4*x+3]
			if p[0] == p[1] && p[1] == p[2] {
				v := mapped[x]
				o[4*x], o[4*x+1], o[4*x+2], o[4*x+3] = v, v, v, 0xFF
				continue
			}
			_, cb, cr := ycc(float64(p[0]), float64(p[1]), float64(p[2]))
			o[4*x], o[4*x+1], o[4*x+2] = rgbOf(float64(mapped[x]), cb, cr)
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
	var lut [256]uint8
	for v := range lut {
		lut[v] = clamp8((float64(v) - lo) * 255 / (hi - lo))
	}
	return mapLuma(ctx, dst, m, func(_ int, luma, out []uint8) {
		for x, v := range luma {
			out[x] = lut[v]
		}
	})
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
	ci0, ci1, cax := make([]int, w), make([]int, w), make([]float64, w)
	for x := range w {
		f := (float64(x)+0.5)/tw - 0.5
		i0 := int(math.Floor(f))
		ci0[x], ci1[x], cax[x] = max(0, i0), min(tx-1, i0+1), f-float64(i0)
	}
	return mapLuma(ctx, dst, m, func(y int, luma, out []uint8) {
		f := (float64(y)+0.5)/th - 0.5
		j0 := int(math.Floor(f))
		ay := f - float64(j0)
		top, bottom := luts[max(0, j0)*tx:], luts[min(ty-1, j0+1)*tx:]
		for x, v := range luma {
			i0, i1, ax := ci0[x], ci1[x], cax[x]
			out[x] = clamp8((1-ay)*((1-ax)*top[i0][v]+ax*top[i1][v]) + ay*((1-ax)*bottom[i0][v]+ax*bottom[i1][v]))
		}
	})
}

// slide replaces each value of a line of n values (at stride s from off) by the max or min over the 2 r + 1
// values around it inside the line, by van Herk, "A fast algorithm for local minimum and maximum filters on
// rectangular and octagonal kernels", Pattern Recognition Letters 13 (1992), and Gil and Werman (1993): the line,
// padded by r neutral values at each end, is cut into blocks of 2 r + 1; the window at i is the suffix of one block
// and the prefix of the next, so each value costs three comparisons. g and h hold n + 2 r values.
func slide(p []uint8, off, n, s, r int, isMax bool, g, h []uint8) {
	k := 2*r + 1
	pick := func(a, b uint8) uint8 {
		if isMax {
			return max(a, b)
		}
		return min(a, b)
	}
	var neutral uint8
	if !isMax {
		neutral = 255
	}
	m := n + 2*r
	val := func(i int) uint8 {
		if i < r || i >= r+n {
			return neutral
		}
		return p[off+(i-r)*s]
	}
	for b := 0; b < m; b += k {
		e := min(m, b+k)
		g[b] = val(b)
		for i := b + 1; i < e; i++ {
			g[i] = pick(g[i-1], val(i))
		}
		h[e-1] = val(e - 1)
		for i := e - 2; i >= b; i-- {
			h[i] = pick(h[i+1], val(i))
		}
	}
	for i := range n {
		p[off+i*s] = pick(h[i], g[i+2*r])
	}
}

func MinMax(g *Gray, r int, isMax bool) {
	n := max(g.W, g.H) + 2*r
	pre := make([]uint8, n)
	suf := make([]uint8, n)
	for y := range g.H {
		slide(g.Pix, y*g.W, g.W, 1, r, isMax, pre, suf)
	}
	for x := range g.W {
		slide(g.Pix, x, g.H, g.W, r, isMax, pre, suf)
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
// the same side; each pixel is multiplied by 255 over the estimate, that gain read bilinearly at its place.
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
	// The gain 255 / background on the small grid, interpolated bilinearly (./README.md, 算法: 去阴影).
	out := orNew(dst, w, h)
	ff := float64(f)
	cx0, cx1, cax := make([]int, w), make([]int, w), make([]uint64, w)
	for x := range w {
		sx := (float64(x)+0.5)/ff - 0.5
		x0 := int(math.Floor(sx))
		cx0[x], cx1[x], cax[x] = max(0, min(sw-1, x0)), min(sw-1, x0+1), uint64((sx-float64(x0))*256+0.5)
	}
	gain := make([]uint64, 3*sw)
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		sy := (float64(y)+0.5)/ff - 0.5
		y0 := int(math.Floor(sy))
		ay := sy - float64(y0)
		y1 := min(sh-1, y0+1)
		y0 = max(0, min(sh-1, y0))
		for c := range 3 {
			e := est[c].Pix
			for x := range sw {
				b := (1-ay)*float64(e[y0*sw+x]) + ay*float64(e[y1*sw+x])
				gain[c*sw+x] = uint64(255 * 65536 / math.Max(b, 1))
			}
		}
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		o := out.Pix[y*out.Stride : y*out.Stride+4*w]
		for x := range w {
			x0, x1, ax := cx0[x], cx1[x], cax[x]
			for c := range 3 {
				g := (gain[c*sw+x0]*(256-ax) + gain[c*sw+x1]*ax) >> 8
				o[4*x+c] = uint8(min(255, (uint64(row[4*x+c])*g+1<<15)>>16)) //nolint:gosec // at most 255
			}
			o[4*x+3] = 0xFF
		}
	}
	return out, nil
}
