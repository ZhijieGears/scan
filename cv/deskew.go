package cv

import (
	"context"
	"math"
	"slices"
)

type Skew struct {
	// Angle of the text lines, counter-clockwise on the screen, in degrees.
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
	var xs, ys []float32
	for y := range ink.H {
		for x, v := range ink.Pix[y*ink.W : (y+1)*ink.W] {
			if v == 0 {
				xs = append(xs, float32(x)+0.5)
				ys = append(ys, float32(y)+0.5)
			}
		}
	}
	if len(xs) < 50 {
		return Skew{}, nil
	}
	diag := math.Hypot(float64(g.W), float64(g.H))
	bins := make([]float64, int(diag)+4)
	score := func(deg float64, vertical bool) float64 {
		t := deg * math.Pi / 180
		s, c := float32(math.Sin(t)), float32(math.Cos(t))
		// Lines at angle t (counter-clockwise, y down) keep x sin t + y cos t fixed along them; vertical lines
		// turned by t keep x cos t − y sin t fixed.
		a, b := s, c
		if vertical {
			a, b = c, -s
		}
		off := float32(diag/2 + 1)
		cx, cy := float32(g.W)/2, float32(g.H)/2
		clear(bins)
		for i := range xs {
			// Each point is shared between the two nearest bins, and the profile is smoothed over three bins:
			// on a pixel grid the projected positions fall on lattices (spacing 1/√2 at 45°) that would
			// otherwise give every angle near 0° and 45° a sharp but false profile.
			v := a*(xs[i]-cx) + b*(ys[i]-cy) + off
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
			v := score(d, vertical)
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
		scores = append(scores, score(a, vertical))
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
