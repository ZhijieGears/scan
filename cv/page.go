package cv

import (
	"context"
	"image"
	"math"
	"slices"
)

const (
	ReasonNoBoundary    = "no_boundary"
	ReasonLowConfidence = "low_confidence"
)

type Page struct {
	Found      bool
	Corners    Quad
	Confidence float64
	Reason     string
	// Outside is the share of the quadrilateral's perimeter outside the image.
	Outside float64
}

// line is ρ = x cos θ + y sin θ in the coordinates of the analysis image.
type line struct {
	theta, rho float64
	votes      int
	border     bool
}

func (l line) normal() (float64, float64) { return math.Cos(l.theta), math.Sin(l.theta) }

func intersect(a, b line) (Point, bool) {
	ca, sa := a.normal()
	cb, sb := b.normal()
	d := ca*sb - sa*cb
	if math.Abs(d) < 1e-9 {
		return Point{}, false
	}
	return Point{(a.rho*sb - b.rho*sa) / d, (ca*b.rho - cb*a.rho) / d}, true
}

// edges is the result of Canny's edge detector (Canny, "A computational approach to edge detection", IEEE
// Transactions on Pattern Analysis and Machine Intelligence 8 (1986)) on the colour image: the gradient of each
// pixel is that of the channel where it is largest, thinned to its maxima across the edge and kept by hysteresis.
type edges struct {
	w, h   int
	on     []bool
	angle  []float32 // direction of the gradient, radians in [0, π)
	gx, gy []float32
}

const (
	pageSide  = 640
	edgeHigh  = 5.0
	edgeLow   = 2.5
	thetaBins = 360
)

func gaussian(sigma float64) []float32 {
	r := int(math.Ceil(3 * sigma))
	k := make([]float32, 2*r+1)
	s := 0.0
	for i := -r; i <= r; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		k[i+r] = float32(v)
		s += v
	}
	for i := range k {
		k[i] /= float32(s)
	}
	return k
}

// blur convolves a plane with the kernel k along both axes, repeating the edge pixels.
func blur(p []float32, w, h int, k []float32) {
	r := len(k) / 2
	tmp := make([]float32, max(w, h))
	for y := range h {
		row := p[y*w : (y+1)*w]
		for x := range w {
			s := float32(0)
			for i, kv := range k {
				s += kv * row[min(w-1, max(0, x+i-r))]
			}
			tmp[x] = s
		}
		copy(row, tmp[:w])
	}
	for x := range w {
		for y := range h {
			s := float32(0)
			for i, kv := range k {
				s += kv * p[min(h-1, max(0, y+i-r))*w+x]
			}
			tmp[y] = s
		}
		for y := range h {
			p[y*w+x] = tmp[y]
		}
	}
}

func findEdges(m *image.RGBA, sigma float64) *edges {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	e := &edges{w: w, h: h, on: make([]bool, w*h), angle: make([]float32, w*h), gx: make([]float32, w*h), gy: make([]float32, w*h)}
	mag := make([]float32, w*h)
	k := gaussian(sigma)
	plane := make([]float32, w*h)
	for c := range 3 {
		for y := range h {
			for x := range w {
				plane[y*w+x] = float32(m.Pix[y*m.Stride+4*x+c])
			}
		}
		blur(plane, w, h, k)
		at := func(x, y int) float32 { return plane[min(h-1, max(0, y))*w+min(w-1, max(0, x))] }
		for y := range h {
			for x := range w {
				// Sobel's operator, divided by 8 to give levels per pixel.
				gx := (at(x+1, y-1) + 2*at(x+1, y) + at(x+1, y+1) - at(x-1, y-1) - 2*at(x-1, y) - at(x-1, y+1)) / 8
				gy := (at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1) - at(x-1, y-1) - 2*at(x, y-1) - at(x+1, y-1)) / 8
				if v := gx*gx + gy*gy; v > mag[y*w+x] {
					mag[y*w+x], e.gx[y*w+x], e.gy[y*w+x] = v, gx, gy
				}
			}
		}
	}
	strong := make([]uint8, w*h)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			v := mag[i]
			if v < edgeLow*edgeLow {
				continue
			}
			a := math.Atan2(float64(e.gy[i]), float64(e.gx[i]))
			if a < 0 {
				a += math.Pi
			}
			e.angle[i] = float32(a)
			var dx, dy int
			switch {
			case a < math.Pi/8 || a >= 7*math.Pi/8:
				dx = 1
			case a < 3*math.Pi/8:
				dx, dy = 1, 1
			case a < 5*math.Pi/8:
				dy = 1
			default:
				dx, dy = -1, 1
			}
			if v < mag[i+dy*w+dx] || v <= mag[i-dy*w-dx] {
				continue
			}
			strong[i] = 1
			if v >= edgeHigh*edgeHigh {
				strong[i] = 2
			}
		}
	}
	stack := []int{}
	for i, s := range strong {
		if s == 2 {
			e.on[i] = true
			stack = append(stack, i)
		}
	}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y := i%w, i/w
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				xx, yy := x+dx, y+dy
				if xx < 0 || yy < 0 || xx >= w || yy >= h {
					continue
				}
				j := yy*w + xx
				if strong[j] == 1 && !e.on[j] {
					e.on[j] = true
					stack = append(stack, j)
				}
			}
		}
	}
	return e
}

// hough votes every edge pixel for the lines within 3° of the one its gradient is normal to (O'Gorman and
// Clowes, "Finding picture edges through collinearity of feature points", IEEE Transactions on Computers 25
// (1976)), and gives the local maxima with at least minVotes votes, strongest first.
func (e *edges) hough(minVotes int) []line {
	diag := int(math.Ceil(math.Hypot(float64(e.w), float64(e.h))))
	nr := 2*diag + 1
	acc := make([]int32, thetaBins*nr)
	var cosT, sinT [thetaBins]float64
	for t := range thetaBins {
		a := float64(t) * math.Pi / thetaBins
		cosT[t], sinT[t] = math.Cos(a), math.Sin(a)
	}
	const spread = 6 // bins of 0.5°
	for i, on := range e.on {
		if !on {
			continue
		}
		x, y := float64(i%e.w)+0.5, float64(i/e.w)+0.5
		t0 := int(math.Round(float64(e.angle[i]) * thetaBins / math.Pi))
		for d := -spread; d <= spread; d++ {
			t := t0 + d
			flip := false
			if t < 0 {
				t += thetaBins
				flip = true
			} else if t >= thetaBins {
				t -= thetaBins
				flip = true
			}
			_ = flip
			r := int(math.Round(x*cosT[t]+y*sinT[t])) + diag
			acc[t*nr+r]++
		}
	}
	var out []line
	for t := range thetaBins {
		for r := range nr {
			v := acc[t*nr+r]
			if int(v) < minVotes {
				continue
			}
			peak := true
			for dt := -4; dt <= 4 && peak; dt++ {
				for dr := -4; dr <= 4; dr++ {
					if dt == 0 && dr == 0 {
						continue
					}
					tt, rr := t+dt, r+dr
					if tt < 0 {
						tt += thetaBins
						rr = 2*diag - rr
					} else if tt >= thetaBins {
						tt -= thetaBins
						rr = 2*diag - rr
					}
					if rr < 0 || rr >= nr {
						continue
					}
					u := acc[tt*nr+rr]
					if u > v || (u == v && (tt*nr+rr) < (t*nr+r)) {
						peak = false
						break
					}
				}
			}
			if peak {
				out = append(out, line{theta: float64(t) * math.Pi / thetaBins, rho: float64(r - diag), votes: int(v)})
			}
		}
	}
	slices.SortFunc(out, func(a, b line) int { return b.votes - a.votes })
	return out
}

// support is the share of the length of segment a–b inside the image along which an edge pixel within one pixel
// has a gradient within 15° of the segment's normal, and that length.
func (e *edges) support(a, b Point) (float64, float64) {
	nx, ny := -(b.Y - a.Y), b.X-a.X
	n := math.Hypot(nx, ny)
	if n == 0 {
		return 0, 0
	}
	normal := math.Atan2(ny, nx)
	if normal < 0 {
		normal += math.Pi
	}
	steps := int(n)
	hits, inside := 0, 0
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(max(1, steps))
		x, y := a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t
		xi, yi := int(math.Floor(x)), int(math.Floor(y))
		if xi < 1 || yi < 1 || xi >= e.w-1 || yi >= e.h-1 {
			continue
		}
		inside++
		found := false
		for dy := -1; dy <= 1 && !found; dy++ {
			for dx := -1; dx <= 1; dx++ {
				j := (yi+dy)*e.w + xi + dx
				if !e.on[j] {
					continue
				}
				d := math.Abs(float64(e.angle[j]) - normal)
				d = math.Min(d, math.Pi-d)
				if d < 15*math.Pi/180 {
					found = true
					break
				}
			}
		}
		if found {
			hits++
		}
	}
	length := n * float64(inside) / float64(steps+1)
	if inside == 0 {
		return 0, 0
	}
	return float64(hits) / float64(inside), length
}

// FindPage finds the page of a photo as the quadrilateral of four straight edges (Hough lines on Canny edges,
// with the image's own borders standing in for edges cut off by the frame) that is best supported by edges along
// its visible perimeter, preferring large ones; the corners are refined on the image at up to 2048 pixels.
func FindPage(ctx context.Context, m *image.RGBA, minConfidence float64) (Page, error) {
	W, H := m.Rect.Dx(), m.Rect.Dy()
	f := Factor(W, H, pageSide)
	small, err := ShrinkRGBA(ctx, m, f)
	if err != nil {
		return Page{}, err
	}
	w, h := small.Rect.Dx(), small.Rect.Dy()
	e := findEdges(small, 1.5)
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	lines := e.hough(max(10, min(w, h)/8))
	if len(lines) > 40 {
		lines = lines[:40]
	}
	var horiz, vert []line
	for _, l := range lines {
		// A line whose normal is within 45° of vertical runs across the image.
		if l.theta > math.Pi/4 && l.theta < 3*math.Pi/4 {
			horiz = append(horiz, l)
		} else {
			vert = append(vert, l)
		}
	}
	fw, fh := float64(w), float64(h)
	horiz = append(horiz, line{theta: math.Pi / 2, rho: 0, border: true}, line{theta: math.Pi / 2, rho: fh, border: true})
	vert = append(vert, line{theta: 0, rho: 0, border: true}, line{theta: 0, rho: fw, border: true})
	// The height at the image's middle column of a line across, or the x at its middle row of a line down.
	across := func(l line) float64 { c, s := l.normal(); return (l.rho - c*fw/2) / s }
	down := func(l line) float64 { c, s := l.normal(); return (l.rho - s*fh/2) / c }
	type cand struct {
		q            Quad
		conf, score  float64
		outside      float64
		realSides    int
	}
	var best cand
	any := false
	for i, t := range horiz {
		for _, b := range horiz[i+1:] {
			top, bottom := t, b
			if across(top) > across(bottom) {
				top, bottom = bottom, top
			}
			if across(bottom)-across(top) < 0.2*fh {
				continue
			}
			for j, l := range vert {
				if err := ctx.Err(); err != nil {
					return Page{}, err
				}
				for _, r := range vert[j+1:] {
					left, right := l, r
					if down(left) > down(right) {
						left, right = right, left
					}
					if down(right)-down(left) < 0.2*fw {
						continue
					}
					sides := [4]line{top, right, bottom, left}
					var q Quad
					ok := true
					for k := range 4 {
						p, good := intersect(sides[(k+3)%4], sides[k])
						if !good || p.X < -0.5*fw || p.X > 1.5*fw || p.Y < -0.5*fh || p.Y > 1.5*fh {
							ok = false
							break
						}
						q[k] = p
					}
					if !ok || !q.Convex() || q.Area() < 0.1*fw*fh {
						continue
					}
					var supported, visible, perimeter, outsideLen float64
					real := 0
					weak := false
					for k := range 4 {
						a, c := q[k], q[(k+1)%4]
						perimeter += dist(a, c)
						if sides[k].border {
							// A side standing in for one cut off by the frame is visible and unsupported.
							vis := clipLen(a, c, fw, fh)
							visible += vis
							outsideLen += dist(a, c)
							continue
						}
						s, vis := e.support(a, c)
						outsideLen += dist(a, c) - vis
						real++
						if s < 0.25 {
							weak = true
						}
						supported += s * vis
						visible += vis
					}
					if weak || real < 3 || visible == 0 {
						continue
					}
					conf := supported / visible
					score := conf * math.Pow(q.Area()/(fw*fh), 0.3)
					any = true
					if score > best.score {
						best = cand{q: q, conf: conf, score: score, outside: outsideLen / perimeter, realSides: real}
					}
				}
			}
		}
	}
	if !any {
		return Page{Reason: ReasonNoBoundary}, nil
	}
	if best.conf < minConfidence {
		return Page{Confidence: best.conf, Reason: ReasonLowConfidence}, nil
	}
	q := best.q
	for k := range 4 {
		q[k] = Point{q[k].X * float64(f), q[k].Y * float64(f)}
	}
	q, err = refine(ctx, m, q, f)
	if err != nil {
		return Page{}, err
	}
	return Page{Found: true, Corners: q, Confidence: best.conf, Outside: best.outside}, nil
}

// refine moves each side of q onto the strongest step of the luma across it, on m scaled to at most 2048 pixels:
// along 64 points of the side it looks within a band of the coarse scale for the largest derivative across the
// side, fits a line to the points by least squares, drops the fifth farthest from it and fits again. Sides on the
// image's border and sides without a clear step keep their place.
func refine(ctx context.Context, m *image.RGBA, q Quad, coarse int) (Quad, error) {
	W, H := m.Rect.Dx(), m.Rect.Dy()
	f := Factor(W, H, 2048)
	if f >= coarse {
		return q, nil
	}
	small, err := ShrinkRGBA(ctx, m, f)
	if err != nil {
		return q, err
	}
	g, err := GrayOf(ctx, small)
	if err != nil {
		return q, err
	}
	sc := float64(f)
	at := func(x, y float64) float64 {
		x -= 0.5
		y -= 0.5
		x0, y0 := int(math.Floor(x)), int(math.Floor(y))
		if x0 < 0 || y0 < 0 || x0+1 >= g.W || y0+1 >= g.H {
			return math.NaN()
		}
		ax, ay := x-float64(x0), y-float64(y0)
		p := g.Pix
		return (1-ay)*((1-ax)*float64(p[y0*g.W+x0])+ax*float64(p[y0*g.W+x0+1])) +
			ay*((1-ax)*float64(p[(y0+1)*g.W+x0])+ax*float64(p[(y0+1)*g.W+x0+1]))
	}
	band := float64(coarse)/sc*1.5 + 2
	var sides [4]line
	ok := [4]bool{}
	for k := range 4 {
		a := Point{q[k].X / sc, q[k].Y / sc}
		b := Point{q[(k+1)%4].X / sc, q[(k+1)%4].Y / sc}
		dx, dy := b.X-a.X, b.Y-a.Y
		n := math.Hypot(dx, dy)
		nx, ny := -dy/n, dx/n
		var px, py, ws []float64
		for s := 1; s < 64; s++ {
			t := float64(s) / 64
			cx, cy := a.X+dx*t, a.Y+dy*t
			bestD, bestO := 0.0, 0.0
			var prev, cur float64
			prev = math.NaN()
			var ds []float64
			for o := -band; o <= band; o += 0.5 {
				cur = at(cx+nx*o, cy+ny*o)
				if !math.IsNaN(prev) && !math.IsNaN(cur) {
					d := math.Abs(cur - prev)
					ds = append(ds, d)
					if d > bestD {
						bestD, bestO = d, o-0.25
					}
				} else {
					ds = append(ds, 0)
				}
				prev = cur
			}
			if bestD < 2 {
				continue
			}
			px = append(px, cx+nx*bestO)
			py = append(py, cy+ny*bestO)
			ws = append(ws, bestD)
		}
		if len(px) < 16 {
			continue
		}
		l, good := fitLine(px, py)
		if !good {
			continue
		}
		res := make([]float64, len(px))
		c, s := l.normal()
		for i := range px {
			res[i] = math.Abs(px[i]*c + py[i]*s - l.rho)
		}
		sorted := slices.Clone(res)
		slices.Sort(sorted)
		cut := sorted[len(sorted)*4/5]
		var qx, qy []float64
		for i := range px {
			if res[i] <= cut {
				qx = append(qx, px[i])
				qy = append(qy, py[i])
			}
		}
		if l2, good := fitLine(qx, qy); good {
			l = l2
		}
		// A refined side stays within the band of the coarse one, and nearly parallel to it.
		c2, s2 := l.normal()
		if math.Abs(c2*nx+s2*ny) < math.Cos(5*math.Pi/180) {
			continue
		}
		sides[k] = line{theta: l.theta, rho: l.rho * sc}
		sides[k].theta = l.theta
		ok[k] = true
	}
	out := q
	for k := range 4 {
		prev := (k + 3) % 4
		if !ok[k] || !ok[prev] {
			continue
		}
		if p, good := intersect(sides[prev], sides[k]); good && dist(p, q[k]) < 3*float64(coarse) {
			out[k] = p
		}
	}
	// A corner whose sides were not both refined moves with the refined one along its coarse partner.
	for k := range 4 {
		prev := (k + 3) % 4
		if ok[k] == ok[prev] {
			continue
		}
		refined := sides[k]
		other := lineThrough(q[prev], q[k])
		if ok[prev] {
			refined = sides[prev]
			other = lineThrough(q[k], q[(k+1)%4])
		}
		if p, good := intersect(refined, other); good && dist(p, q[k]) < 3*float64(coarse) {
			out[k] = p
		}
	}
	return out, nil
}

func lineThrough(a, b Point) line {
	nx, ny := -(b.Y - a.Y), b.X-a.X
	n := math.Hypot(nx, ny)
	nx, ny = nx/n, ny/n
	return line{theta: math.Atan2(ny, nx), rho: nx*a.X + ny*a.Y}
}

// fitLine is the total least-squares line through the points (the principal axis of their scatter).
func fitLine(xs, ys []float64) (line, bool) {
	n := float64(len(xs))
	if n < 2 {
		return line{}, false
	}
	var mx, my float64
	for i := range xs {
		mx += xs[i]
		my += ys[i]
	}
	mx /= n
	my /= n
	var sxx, syy, sxy float64
	for i := range xs {
		dx, dy := xs[i]-mx, ys[i]-my
		sxx += dx * dx
		syy += dy * dy
		sxy += dx * dy
	}
	// The normal is the eigenvector of the smaller eigenvalue of the scatter matrix.
	theta := 0.5*math.Atan2(2*sxy, sxx-syy) + math.Pi/2
	return line{theta: theta, rho: mx*math.Cos(theta) + my*math.Sin(theta)}, true
}

// clipLen is the length of segment a–b inside the w by h rectangle (Liang and Barsky, "A new concept and method
// for line clipping", ACM Transactions on Graphics 3 (1984)).
func clipLen(a, b Point, w, h float64) float64 {
	t0, t1 := 0.0, 1.0
	dx, dy := b.X-a.X, b.Y-a.Y
	for _, e := range [4][2]float64{{-dx, a.X}, {dx, w - a.X}, {-dy, a.Y}, {dy, h - a.Y}} {
		p, q := e[0], e[1]
		if p == 0 {
			if q < 0 {
				return 0
			}
			continue
		}
		r := q / p
		if p < 0 {
			t0 = math.Max(t0, r)
		} else {
			t1 = math.Min(t1, r)
		}
	}
	if t1 <= t0 {
		return 0
	}
	return (t1 - t0) * math.Hypot(dx, dy)
}
