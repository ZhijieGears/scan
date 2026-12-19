package cv

import (
	"context"
	"math"
	"slices"
)

type Skew struct {
	Angle      float64
	Confidence float64
	Vertical   bool
}

// FindSkew measures the skew of the text lines of g within ±maxAngle by projection profiles (Postl, "Detection of
// linear oblique structures and skew scan in digitized documents", ICPR 1986): the ink is projected onto a line
// across the text lines at each angle, and the angle whose profile has the largest sum of squared differences
// of neighbouring bins wins, as in Leptonica 1.85.0's pixFindSkewSweepAndSearch
// (https://github.com/DanBloomberg/leptonica/blob/1.85.0/src/skew.c). The sweep is done for horizontal and for
// vertical lines; the larger peak says which way they run. The confidence is 1 − mean / peak over the coarse sweep
// of that direction.
func FindSkew(ctx context.Context, g *Gray, maxAngle float64) (Skew, error) {
	win := Window(g.W, g.H, 2)
	ink, err := Sauvola(ctx, g, win, 0.2)
	if err != nil {
		return Skew{}, err
	}
	// Ink points relative to the centre; every fourth of them for the 1° sweep (./README.md, 算法: 纠偏).
	var xs, ys, sxs, sys []float32
	cx, cy := float32(g.W)/2, float32(g.H)/2
	for y := range ink.H {
		for x, v := range ink.Pix[y*ink.W : (y+1)*ink.W] {
			if v == 0 {
				px, py := float32(x)+0.5-cx, float32(y)+0.5-cy
				if len(xs)%4 == 0 {
					sxs, sys = append(sxs, px), append(sys, py)
				}
				xs, ys = append(xs, px), append(ys, py)
			}
		}
	}
	if len(xs) < 50 {
		return Skew{}, nil
	}
	diag := math.Hypot(float64(g.W), float64(g.H))
	bins := make([]float64, int(diag)+4)
	score := func(xs, ys []float32, deg float64, vertical bool) float64 {
		t := deg * math.Pi / 180
		s, c := float32(math.Sin(t)), float32(math.Cos(t))
		a, b := s, c
		if vertical {
			a, b = c, -s
		}
		off := float32(diag/2 + 1)
		clear(bins)
		for i := range xs {
			// Shared bins and a smoothed profile (./README.md, 算法: 纠偏).
			v := a*xs[i] + b*ys[i] + off
			j := int(v)
			f := float64(v - float32(j))
			bins[j] += 1 - f
			bins[j+1] += f
		}
		sum := 0.0
		prev := 0.0
		for i := 1; i < len(bins)-1; i++ {
			sm := bins[i-1] + bins[i] + bins[i+1]
			if i > 1 {
				d := sm - prev
				sum += d * d
			}
			prev = sm
		}
		return sum
	}
	type sweep struct {
		angle, peak, mean float64
	}
	coarse := func(vertical bool) (sweep, error) {
		var best sweep
		n := 0
		for d := -math.Floor(maxAngle); d <= math.Floor(maxAngle); d++ {
			if err := ctx.Err(); err != nil {
				return sweep{}, err
			}
			v := score(sxs, sys, d, vertical)
			best.mean += v
			n++
			if v > best.peak {
				best.peak, best.angle = v, d
			}
		}
		best.mean /= float64(n)
		return best, nil
	}
	h, err := coarse(false)
	if err != nil {
		return Skew{}, err
	}
	v, err := coarse(true)
	if err != nil {
		return Skew{}, err
	}
	best, vertical := h, false
	if v.peak > h.peak {
		best, vertical = v, true
	}
	const step = 0.05
	lo := math.Max(-maxAngle, best.angle-1)
	hi := math.Min(maxAngle, best.angle+1)
	var angles, scores []float64
	for a := lo; a <= hi+1e-9; a += step {
		if err := ctx.Err(); err != nil {
			return Skew{}, err
		}
		angles = append(angles, a)
		scores = append(scores, score(xs, ys, a, vertical))
	}
	// Lines of n pixels move no ink across a bin until the angle reaches about atan(2 / n), so the profile has a
	// plateau at its top rather than a peak; the angle is the middle of the contiguous run within 1 % of the
	// maximum around it.
	top := slices.Max(scores)
	i := slices.Index(scores, top)
	a, b := i, i
	for a > 0 && scores[a-1] >= 0.99*top {
		a--
	}
	for b < len(scores)-1 && scores[b+1] >= 0.99*top {
		b++
	}
	angle := (angles[a] + angles[b]) / 2
	conf := 0.0
	if best.peak > 0 {
		conf = 1 - best.mean/best.peak
	}
	return Skew{Angle: angle, Confidence: conf, Vertical: vertical}, nil
}
