package cv

import (
	"context"
	"math"
)

// Otsu is the threshold of Otsu, "A threshold selection method from gray-level histograms", IEEE Transactions on
// Systems, Man, and Cybernetics 9 (1979): the level t that maximises the between-class variance of the levels at
// or below t and those above; the lowest such level when several tie.
func Otsu(hist *[256]int) int {
	total, sum := 0.0, 0.0
	for v, n := range hist {
		total += float64(n)
		sum += float64(v) * float64(n)
	}
	best, at := -1.0, 0
	w0, s0 := 0.0, 0.0
	for t := range 255 {
		w0 += float64(hist[t])
		s0 += float64(t) * float64(hist[t])
		w1 := total - w0
		if w0 == 0 || w1 == 0 {
			continue
		}
		d := s0/w0 - (sum-s0)/w1
		if v := w0 * w1 * d * d; v > best {
			best, at = v, t
		}
	}
	return at
}

func Threshold(g *Gray, t int) *Gray {
	out := NewGray(g.W, g.H)
	for i, v := range g.Pix {
		if int(v) > t {
			out.Pix[i] = 255
		}
	}
	return out
}

// windowStats calls row for every row y with the mean and the variance of the window of side win (odd) centred on
// each pixel of the row, over the pixels of the window inside the image. It keeps running sums of the window's
// columns, so it needs memory for one row, not an integral image of the page (Shafait, Keysers and Breuel (2008) use
// integral images; the sums are the same). The thresholds compare squares, so no pixel takes a square root.
func windowStats(ctx context.Context, g *Gray, win int, row func(y int, mean, variance []float64)) error {
	r := win / 2
	w, h := g.W, g.H
	// A column of at most 4001 bytes sums to under 2^32, and so do its squares (contract/openapi.yaml, BinarizeStep).
	col := make([]uint32, w)
	colSq := make([]uint32, w)
	mean := make([]float64, w)
	variance := make([]float64, w)
	inv := make([]float64, w)
	for x := range w {
		inv[x] = 1 / float64(min(w-1, x+r)-max(0, x-r)+1)
	}
	add := func(y int) {
		for x, v := range g.Pix[y*w : (y+1)*w] {
			col[x] += uint32(v)
			colSq[x] += uint32(v) * uint32(v)
		}
	}
	sub := func(y int) {
		for x, v := range g.Pix[y*w : (y+1)*w] {
			col[x] -= uint32(v)
			colSq[x] -= uint32(v) * uint32(v)
		}
	}
	for y := range min(r, h) {
		add(y)
	}
	for y := range h {
		if err := check(ctx, y); err != nil {
			return err
		}
		if y+r < h {
			add(y + r)
		}
		if y-r-1 >= 0 {
			sub(y - r - 1)
		}
		perRow := 1 / float64(min(h-1, y+r)-max(0, y-r)+1)
		var s, sq uint64
		for x := range min(r, w) {
			s += uint64(col[x])
			sq += uint64(colSq[x])
		}
		for x := range w {
			if x+r < w {
				s += uint64(col[x+r])
				sq += uint64(colSq[x+r])
			}
			if x-r-1 >= 0 {
				s -= uint64(col[x-r-1])
				sq -= uint64(colSq[x-r-1])
			}
			k := inv[x] * perRow
			m := float64(s) * k
			mean[x] = m
			variance[x] = math.Max(0, float64(sq)*k-m*m)
		}
		row(y, mean, variance)
	}
	return nil
}

func above(v, a, b, variance float64) bool {
	d := v - a
	return d > 0 && d*d > b*b*variance
}

// Sauvola binarises with the threshold m (1 + k (s / 128 − 1)) of Sauvola and Pietikäinen, "Adaptive document
// image binarization", Pattern Recognition 33 (2000), equation (5) with R = 128.
func Sauvola(ctx context.Context, g *Gray, win int, k float64) (*Gray, error) {
	out := NewGray(g.W, g.H)
	err := windowStats(ctx, g, win, func(y int, mean, variance []float64) {
		p := g.Pix[y*g.W : (y+1)*g.W]
		o := out.Pix[y*g.W : (y+1)*g.W]
		for x, v := range p {
			m := mean[x]
			if above(float64(v), m*(1-k), m*k/128, variance[x]) {
				o[x] = 255
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Wolf binarises with the threshold (1 − k) m + k M + k (s / R) (m − M) of Wolf and Jolion, "Extraction and
// recognition of artificial text in multimedia documents", Pattern Analysis and Applications 6 (2004), section
// 3.1: M the darkest level of the page, R the largest standard deviation of any window.
func Wolf(ctx context.Context, g *Gray, win int, k float64) (*Gray, error) {
	darkest := 255
	for _, v := range g.Pix {
		darkest = min(darkest, int(v))
	}
	largest := 0.0
	err := windowStats(ctx, g, win, func(_ int, _, variance []float64) {
		for _, v := range variance {
			largest = math.Max(largest, v)
		}
	})
	if err != nil {
		return nil, err
	}
	R := math.Sqrt(largest)
	if R == 0 {
		R = 1
	}
	M := float64(darkest)
	out := NewGray(g.W, g.H)
	err = windowStats(ctx, g, win, func(y int, mean, variance []float64) {
		p := g.Pix[y*g.W : (y+1)*g.W]
		o := out.Pix[y*g.W : (y+1)*g.W]
		for x, v := range p {
			m := mean[x]
			if above(float64(v), (1-k)*m+k*M, k*(m-M)/R, variance[x]) {
				o[x] = 255
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Window is the default window: 2 % of the shorter side (about one line of 12-point text on a page), odd, at
// least 15 (contract/openapi.yaml, BinarizeStep).
func Window(w, h int, percent float64) int {
	v := max(15, int(math.Round(float64(min(w, h))*percent/100)))
	return v | 1
}
