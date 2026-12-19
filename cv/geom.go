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

// Homography is the 3 by 3 matrix of Hartley and Zisserman (2004) section 2.3 with its last element 1.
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
	// Zhang and He (2007) number the corners m1 (0, 0), m2 (w, 0), m3 (0, h), m4 (w, h).
	m := [4][3]float64{
		{q[0].X - u0, q[0].Y - v0, 1},
		{q[1].X - u0, q[1].Y - v0, 1},
		{q[3].X - u0, q[3].Y - v0, 1},
		{q[2].X - u0, q[2].Y - v0, 1},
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
	// Equation (11) of Zhang and He (2007) with the principal point already subtracted.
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

// Warp writes the w by h image whose pixel centre (u, v) shows m at H(u, v), read bilinearly at continuous
// coordinates (./README.md, 算法: 坐标与角度), fill outside m. Along a row the numerators and the denominator of H grow
// by constant steps, and the weights are 8-bit fixed point, as OpenCV 5.1's remap does with its INTER_BITS.
func Warp(ctx context.Context, m *image.RGBA, w, h int, fill [3]uint8, H Homography) (*image.RGBA, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := m.Rect.Dx(), m.Rect.Dy()
	f := [4]uint32{uint32(fill[0]), uint32(fill[1]), uint32(fill[2]), 0xFF}
	px := func(x, y int) [4]uint32 {
		if x < 0 || y < 0 || x >= sw || y >= sh {
			return f
		}
		p := m.Pix[y*m.Stride+4*x:]
		return [4]uint32{uint32(p[0]), uint32(p[1]), uint32(p[2]), 0xFF}
	}
	for v := range h {
		if err := check(ctx, v); err != nil {
			return nil, err
		}
		vy := float64(v) + 0.5
		X, Y, W := H[0]*0.5+H[1]*vy+H[2], H[3]*0.5+H[4]*vy+H[5], H[6]*0.5+H[7]*vy+1
		row := out.Pix[v*out.Stride:][:4*w]
		for u := range w {
			r := 1 / W
			x, y := X*r-0.5, Y*r-0.5
			X, Y, W = X+H[0], Y+H[3], W+H[6]
			o := row[4*u : 4*u+4 : 4*u+4]
			if !(x > -1 && y > -1 && x < float64(sw) && y < float64(sh)) {
				o[0], o[1], o[2], o[3] = fill[0], fill[1], fill[2], 0xFF
				continue
			}
			x0, y0 := int(x+1)-1, int(y+1)-1
			fx, fy := uint32((x-float64(x0))*256+0.5), uint32((y-float64(y0))*256+0.5)
			w00, w10, w01, w11 := (256-fx)*(256-fy), fx*(256-fy), (256-fx)*fy, fx*fy
			if x0 >= 0 && y0 >= 0 && x0+1 < sw && y0+1 < sh {
				a := m.Pix[y0*m.Stride+4*x0:]
				b := m.Pix[(y0+1)*m.Stride+4*x0:]
				for c := range 3 {
					o[c] = uint8((w00*uint32(a[c]) + w10*uint32(a[4+c]) + w01*uint32(b[c]) + w11*uint32(b[4+c]) + 1<<15) >> 16) //nolint:gosec // weights sum to 65536
				}
				o[3] = 0xFF
				continue
			}
			p00, p10, p01, p11 := px(x0, y0), px(x0+1, y0), px(x0, y0+1), px(x0+1, y0+1)
			for c := range 4 {
				o[c] = uint8((w00*p00[c] + w10*p10[c] + w01*p01[c] + w11*p11[c] + 1<<15) >> 16) //nolint:gosec // weights sum to 65536
			}
		}
	}
	return out, nil
}

func Rectify(ctx context.Context, m *image.RGBA, q Quad, w, h int, fill [3]uint8) (*image.RGBA, error) {
	rect := [4]Point{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	H, err := HomographyFrom(rect, q)
	if err != nil {
		return nil, err
	}
	return Warp(ctx, m, w, h, fill, H)
}

// Rotate turns m counter-clockwise on the screen about its centre, on a canvas that keeps every corner
// (contract/openapi.yaml, DeskewStep).
func Rotate(ctx context.Context, m *image.RGBA, angle float64, fill [3]uint8) (*image.RGBA, error) {
	w, h := float64(m.Rect.Dx()), float64(m.Rect.Dy())
	c, s := math.Cos(angle*math.Pi/180), math.Sin(angle*math.Pi/180)
	bw := math.Abs(w*c) + math.Abs(h*s)
	bh := math.Abs(w*s) + math.Abs(h*c)
	ow, oh := max(1, int(math.Ceil(bw-1e-6))), max(1, int(math.Ceil(bh-1e-6)))
	cx, cy, ox, oy := w/2, h/2, float64(ow)/2, float64(oh)/2
	return Warp(ctx, m, ow, oh, fill, Homography{c, -s, cx - ox*c + oy*s, s, c, cy - ox*s - oy*c, 0, 0})
}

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
