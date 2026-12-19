package cv

import (
	"context"
	"image"
	"math"
)

// reflect is the index scipy.ndimage reads for i outside [0, n) in its mode reflect (d c b a | a b c d | d c b a),
// which scikit-image 0.26 measure.blur_effect uses.
func reflect(i, n int) int {
	for i < 0 || i >= n {
		if i < 0 {
			i = -i - 1
		}
		if i >= n {
			i = 2*n - i - 1
		}
	}
	return i
}

// BlurEffect is the no-reference blur metric of Crété-Roffet, Dolmiere, Ladret and Nicolas, "The blur effect:
// perception and estimation with a new no-reference perceptual blur metric", SPIE Electronic Imaging (2007), as
// scikit-image 0.26 measure.blur_effect computes it
// (https://github.com/scikit-image/scikit-image/blob/v0.26.0/src/skimage/measure/_blur_effect.py): along each axis,
// the Sobel derivative of the image and of the image averaged over 11 pixels along that axis; the share of the
// derivative the averaging takes away, summed over the image without a border of two pixels before and one after;
// the larger of the two axes. 0 is sharp, 1 is flat.
func BlurEffect(g *Gray) float64 {
	w, h := g.W, g.H
	if w < 4 || h < 4 {
		return 0
	}
	img := make([]float64, w*h)
	for i, v := range g.Pix {
		img[i] = float64(v) / 255
	}
	const size = 11
	worst := 0.0
	for axis := range 2 {
		filt := make([]float64, w*h)
		for y := range h {
			for x := range w {
				s := 0.0
				for d := -size / 2; d <= size/2; d++ {
					if axis == 0 {
						s += img[reflect(y+d, h)*w+x]
					} else {
						s += img[y*w+reflect(x+d, w)]
					}
				}
				filt[y*w+x] = s / size
			}
		}
		var m1, m2 float64
		for y := 2; y < h-1; y++ {
			for x := 2; x < w-1; x++ {
				a := math.Abs(sobel(img, w, h, x, y, axis))
				b := math.Abs(sobel(filt, w, h, x, y, axis))
				m1 += a
				m2 += math.Max(0, a-b)
			}
		}
		if m1 > 0 {
			worst = math.Max(worst, math.Abs(m1-m2)/m1)
		}
	}
	return worst
}

// sobel is the derivative along axis (0: rows, 1: columns) smoothed by [1 2 1] across it, at (x, y), reading
// outside the plane by reflection.
func sobel(p []float64, w, h, x, y, axis int) float64 {
	at := func(xx, yy int) float64 { return p[reflect(yy, h)*w+reflect(xx, w)] }
	if axis == 0 {
		return (at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1)) - (at(x-1, y-1) + 2*at(x, y-1) + at(x+1, y-1))
	}
	return (at(x+1, y-1) + 2*at(x+1, y) + at(x+1, y+1)) - (at(x-1, y-1) + 2*at(x-1, y) + at(x-1, y+1))
}

// LaplacianVariance is the variance of the 4-neighbour Laplacian over the inner pixels (Pech-Pacheco, Cristóbal,
// Chamorro-Martínez and Fernández-Valdivia, "Diatom autofocusing in brightfield microscopy: a comparative
// study", ICPR 2000).
func LaplacianVariance(g *Gray) float64 {
	w, h := g.W, g.H
	var s, sq, n float64
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			v := float64(g.Pix[i-1]) + float64(g.Pix[i+1]) + float64(g.Pix[i-w]) + float64(g.Pix[i+w]) - 4*float64(g.Pix[i])
			s += v
			sq += v * v
			n++
		}
	}
	if n == 0 {
		return 0
	}
	m := s / n
	return sq/n - m*m
}

// paperLevel is the median luma of the pixels above the Otsu threshold: the paper.
func paperLevel(g *Gray) int {
	hist := g.Histogram()
	t := Otsu(&hist)
	n := 0
	for v := t + 1; v < 256; v++ {
		n += hist[v]
	}
	acc := 0
	for v := t + 1; v < 256; v++ {
		acc += hist[v]
		if 2*acc >= n {
			return v
		}
	}
	return 255
}

// components labels the 4-connected regions of mask and calls each with its pixel count and whether it touches
// the frame of margin pixels around the plane's edge.
func components(mask []bool, w, h, margin int, each func(n int, edge bool, pixels []int)) {
	seen := make([]bool, len(mask))
	var stack, pix []int
	for i, on := range mask {
		if !on || seen[i] {
			continue
		}
		seen[i] = true
		stack = append(stack[:0], i)
		pix = pix[:0]
		edge := false
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			pix = append(pix, j)
			x, y := j%w, j/w
			if x < margin || y < margin || x >= w-margin || y >= h-margin {
				edge = true
			}
			for _, k := range [4]int{j - 1, j + 1, j - w, j + w} {
				if k < 0 || k >= len(mask) || (k == j-1 && x == 0) || (k == j+1 && x == w-1) {
					continue
				}
				if mask[k] && !seen[k] {
					seen[k] = true
					stack = append(stack, k)
				}
			}
		}
		each(len(pix), edge, pix)
	}
}

// Glare is the share of the page washed out by highlights: pixels whose luma is at least 245 (clipped, or nearly,
// by the camera) and 12 levels above the paper's, whose channels differ by at most 30 (white light), in 4-connected
// patches of at least 0.05 % of the page. A page whose paper is at 243 or above (a scan) scores 0.
func Glare(m *image.RGBA) float64 {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	g := grayNoCtx(m)
	p := paperLevel(g)
	if p >= 243 {
		return 0
	}
	cut := math.Max(float64(p)+12, 245)
	mask := make([]bool, w*h)
	for y := range h {
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			r, gg, b := row[4*x], row[4*x+1], row[4*x+2]
			if float64(g.Pix[y*w+x]) >= cut && max(r, gg, b)-min(r, gg, b) <= 30 {
				mask[y*w+x] = true
			}
		}
	}
	minArea := int(math.Ceil(0.0005 * float64(w*h)))
	total := 0
	components(mask, w, h, 0, func(n int, _ bool, _ []int) {
		if n >= minArea {
			total += n
		}
	})
	return float64(total) / float64(w*h)
}

func grayNoCtx(m *image.RGBA) *Gray {
	g, _ := GrayOf(context.Background(), m)
	return g
}

// Occlusion is the share of the page covered by solid objects from its edge: pixels whose channels differ from the
// paper's colour by more than 60 levels, opened by a square of 4 % of the shorter side (removing text and rules),
// in 4-connected regions that reach within 2 % of the shorter side of the page's edge.
func Occlusion(m *image.RGBA) float64 {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	paper := Paper(m)
	g := NewGray(w, h)
	for y := range h {
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			d := 0
			for c := range 3 {
				d = max(d, abs(int(row[4*x+c])-int(paper[c])))
			}
			if d > 60 {
				g.Pix[y*w+x] = 255
			}
		}
	}
	r := max(1, int(math.Round(0.04*float64(min(w, h))/2)))
	MinMax(g, r, false)
	MinMax(g, r, true)
	mask := make([]bool, w*h)
	for i, v := range g.Pix {
		mask[i] = v == 255
	}
	margin := max(1, int(math.Round(0.02*float64(min(w, h)))))
	total := 0
	components(mask, w, h, margin, func(n int, edge bool, _ []int) {
		if edge {
			total += n
		}
	})
	return float64(total) / float64(w*h)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// CutContent is the longest share of a side of the image along which ink touches it: m is first normalised by its
// background (Background, with a window of 4 % of its shorter side, so shadows and uneven light are not ink), ink is
// Otsu's dark class of the result and at most 160, looked for in a strip of 1 % of the shorter side; a side whose
// strip is ink along more than 90 % of it is taken for a dark frame (a scanner's lid) and skipped.
func CutContent(ctx context.Context, m *image.RGBA) (float64, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	n, err := Background(ctx, m, max(15, int(math.Round(0.04*float64(min(w, h))))))
	if err != nil {
		return 0, err
	}
	g, err := GrayOf(ctx, n)
	if err != nil {
		return 0, err
	}
	hist := g.Histogram()
	t := min(Otsu(&hist), 160)
	strip := max(1, int(math.Round(0.01*float64(min(g.W, g.H)))))
	worst := 0.0
	side := func(n int, ink func(i, d int) bool) {
		hits := 0
		for i := range n {
			for d := range strip {
				if ink(i, d) {
					hits++
					break
				}
			}
		}
		share := float64(hits) / float64(n)
		if share <= 0.9 {
			worst = math.Max(worst, share)
		}
	}
	dark := func(x, y int) bool { return int(g.Pix[y*g.W+x]) <= t }
	side(g.W, func(i, d int) bool { return dark(i, d) })
	side(g.W, func(i, d int) bool { return dark(i, g.H-1-d) })
	side(g.H, func(i, d int) bool { return dark(d, i) })
	side(g.H, func(i, d int) bool { return dark(g.W-1-d, i) })
	return worst, nil
}
