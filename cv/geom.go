package cv

import (
	"context"
	"errors"
	"image"
	"math"
)

type Point struct{ X, Y float64 }

// Quad lists top left, top right, bottom right, bottom left (contract/openapi.yaml, Quad).
type Quad [4]Point

// Homography maps (x, y) to ((h0 x + h1 y + h2) / w, (h3 x + h4 y + h5) / w) with w = h6 x + h7 y + 1.
type Homography [8]float64

func (h *Homography) Map(x, y float64) (float64, float64) {
	w := h[6]*x + h[7]*y + 1
	return (h[0]*x + h[1]*y + h[2]) / w, (h[3]*x + h[4]*y + h[5]) / w
}

var ErrDegenerate = errors.New("the four points do not determine a homography")

// HomographyFrom solves the eight linear equations of the direct linear transform for four correspondences
// src[i] → dst[i] (Hartley and Zisserman, Multiple View Geometry, 2nd ed. (2004), section 4.1), by Gaussian
// elimination with partial pivoting.
func HomographyFrom(src, dst [4]Point) (Homography, error) {
	var a [8][9]float64
	for i := range 4 {
		x, y, u, v := src[i].X, src[i].Y, dst[i].X, dst[i].Y
		a[2*i] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		a[2*i+1] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}
	for c := range 8 {
		p := c
		for r := c + 1; r < 8; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		if math.Abs(a[p][c]) < 1e-12 {
			return Homography{}, ErrDegenerate
		}
		a[c], a[p] = a[p], a[c]
		for r := range 8 {
			if r == c {
				continue
			}
			f := a[r][c] / a[c][c]
			for k := c; k < 9; k++ {
				a[r][k] -= f * a[c][k]
			}
		}
	}
	var h Homography
	for i := range 8 {
		h[i] = a[i][8] / a[i][i]
	}
	return h, nil
}

func dist(a, b Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// Convex is true when q is a convex quadrilateral, its corners in clockwise order on the screen.
func (q Quad) Convex() bool {
	for i := range 4 {
		a, b, c := q[i], q[(i+1)%4], q[(i+2)%4]
		if (b.X-a.X)*(c.Y-b.Y)-(b.Y-a.Y)*(c.X-b.X) <= 0 {
			return false
		}
	}
	return true
}

func (q Quad) Area() float64 {
	s := 0.0
	for i := range 4 {
		a, b := q[i], q[(i+1)%4]
		s += a.X*b.Y - b.X*a.Y
	}
	return math.Abs(s) / 2
}

// RectSize is the rectangle q is the picture of. The aspect ratio follows Zhang and He, "Whiteboard scanning and
// image enhancement", Digital Signal Processing 17 (2007), section 3: a pinhole camera with square pixels and its
// principal point at (u0, v0), the centre of the w by h image; when the corners are nearly a parallelogram, or the
// focal length comes out imaginary, the mean lengths of opposite sides give it. The height is the longer of the
// left and right sides.
func RectSize(q Quad, w, h int) (int, int) {
	left, right := dist(q[0], q[3]), dist(q[1], q[2])
	top, bottom := dist(q[0], q[1]), dist(q[3], q[2])
	height := math.Max(left, right)
	ratio := (top + bottom) / (left + right)
	if r, ok := perspectiveRatio(q, float64(w)/2, float64(h)/2); ok {
		ratio = r
	}
	return max(1, int(math.Round(height*ratio))), max(1, int(math.Round(height)))
}

func perspectiveRatio(q Quad, u0, v0 float64) (float64, bool) {
	// Zhang and He number the corners m1 (0, 0), m2 (w, 0), m3 (0, h), m4 (w, h).
	m := [4][3]float64{
		{q[0].X - u0, q[0].Y - v0, 1}, {q[1].X - u0, q[1].Y - v0, 1},
		{q[3].X - u0, q[3].Y - v0, 1}, {q[2].X - u0, q[2].Y - v0, 1},
	}
	cross := func(a, b [3]float64) [3]float64 {
		return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	c14 := cross(m[0], m[3])
	k2 := dot(c14, m[2]) / dot(cross(m[1], m[3]), m[2])
	k3 := dot(c14, m[1]) / dot(cross(m[2], m[3]), m[1])
	var n2, n3 [3]float64
	for i := range 3 {
		n2[i] = k2*m[1][i] - m[0][i]
		n3[i] = k3*m[2][i] - m[0][i]
	}
	// Equation (11) of Zhang and He with the principal point already subtracted.
	den := n2[2] * n3[2]
	if math.Abs(k2-1) < 0.01 && math.Abs(k3-1) < 0.01 || math.Abs(den) < 1e-9 {
		return 0, false
	}
	f2 := -(n2[0]*n3[0] + n2[1]*n3[1]) / den
	if !(f2 > 0) || math.IsInf(f2, 0) {
		return 0, false
	}
	num := (n2[0]*n2[0]+n2[1]*n2[1])/f2 + n2[2]*n2[2]
	dn := (n3[0]*n3[0]+n3[1]*n3[1])/f2 + n3[2]*n3[2]
	r := math.Sqrt(num / dn)
	if !(r > 0) || math.IsInf(r, 0) {
		return 0, false
	}
	return r, true
}

// sampler reads an opaque RGBA image bilinearly at continuous coordinates (pixel centres at +0.5); outside the
// image it gives fill.
type sampler struct {
	m    *image.RGBA
	w, h int
	fill [4]uint8
}

func (s *sampler) at(x, y float64, out []uint8) {
	x -= 0.5
	y -= 0.5
	if x < -1 || y < -1 || x > float64(s.w) || y > float64(s.h) || math.IsNaN(x) || math.IsNaN(y) {
		copy(out, s.fill[:])
		return
	}
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	var px [4][4]uint8
	for k, d := range [4][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		xi, yi := x0+d[0], y0+d[1]
		if xi < 0 || yi < 0 || xi >= s.w || yi >= s.h {
			px[k] = s.fill
			continue
		}
		o := yi*s.m.Stride + 4*xi
		copy(px[k][:], s.m.Pix[o:o+4])
	}
	w00, w10, w01, w11 := (1-fx)*(1-fy), fx*(1-fy), (1-fx)*fy, fx*fy
	for c := range 4 {
		out[c] = clamp8(w00*float64(px[0][c]) + w10*float64(px[1][c]) + w01*float64(px[2][c]) + w11*float64(px[3][c]))
	}
}

// Warp writes the w by h image whose pixel centre (u, v) shows m at back(u, v).
func Warp(ctx context.Context, m *image.RGBA, w, h int, fill [3]uint8, back func(u, v float64) (float64, float64)) (*image.RGBA, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	s := sampler{m: m, w: m.Rect.Dx(), h: m.Rect.Dy(), fill: [4]uint8{fill[0], fill[1], fill[2], 0xFF}}
	for v := range h {
		if err := check(ctx, v); err != nil {
			return nil, err
		}
		row := out.Pix[v*out.Stride : v*out.Stride+4*w]
		for u := range w {
			x, y := back(float64(u)+0.5, float64(v)+0.5)
			s.at(x, y, row[4*u:4*u+4])
		}
	}
	return out, nil
}

// Rectify maps the quadrilateral q of m onto a w by h rectangle; outside m it is fill.
func Rectify(ctx context.Context, m *image.RGBA, q Quad, w, h int, fill [3]uint8) (*image.RGBA, error) {
	rect := [4]Point{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	H, err := HomographyFrom(rect, q)
	if err != nil {
		return nil, err
	}
	return Warp(ctx, m, w, h, fill, H.Map)
}

// Rotate turns m by angle degrees counter-clockwise on the screen about its centre, on a canvas that keeps every
// corner, filled with fill.
func Rotate(ctx context.Context, m *image.RGBA, angle float64, fill [3]uint8) (*image.RGBA, error) {
	w, h := float64(m.Rect.Dx()), float64(m.Rect.Dy())
	c, s := math.Cos(angle*math.Pi/180), math.Sin(angle*math.Pi/180)
	bw := math.Abs(w*c) + math.Abs(h*s)
	bh := math.Abs(w*s) + math.Abs(h*c)
	ow, oh := max(1, int(math.Ceil(bw-1e-6))), max(1, int(math.Ceil(bh-1e-6)))
	cx, cy, ox, oy := w/2, h/2, float64(ow)/2, float64(oh)/2
	// A counter-clockwise turn on the screen (y down) takes (dx, dy) to (dx c + dy s, −dx s + dy c); back is
	// the clockwise turn.
	return Warp(ctx, m, ow, oh, fill, func(u, v float64) (float64, float64) {
		dx, dy := u-ox, v-oy
		return cx + dx*c - dy*s, cy + dx*s + dy*c
	})
}

// QuarterTurn turns m clockwise by quarter quarters of a turn, exactly.
func QuarterTurn(m *image.RGBA, quarters int) *image.RGBA {
	quarters = ((quarters % 4) + 4) % 4
	if quarters == 0 {
		return m
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	ow, oh := w, h
	if quarters%2 == 1 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			var u, v int
			switch quarters {
			case 1:
				u, v = h-1-y, x
			case 2:
				u, v = w-1-x, h-1-y
			default:
				u, v = y, w-1-x
			}
			copy(out.Pix[v*out.Stride+4*u:v*out.Stride+4*u+4], m.Pix[y*m.Stride+4*x:y*m.Stride+4*x+4])
		}
	}
	return out
}
