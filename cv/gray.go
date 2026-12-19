// Package cv is the classical computer vision of the scan Gear (./README.md, 算法).
package cv

import (
	"context"
	"image"
	"math"
)

type Gray struct {
	Pix  []uint8
	W, H int
}

var White = [3]uint8{255, 255, 255}

func NewGray(w, h int) *Gray { return &Gray{Pix: make([]uint8, w*h), W: w, H: h} }

func (g *Gray) At(x, y int) uint8 { return g.Pix[y*g.W+x] }

// checkEvery is the rows between two looks at the deadline (./README.md, 上限、内存与时间).
const checkEvery = 64

func check(ctx context.Context, y int) error {
	if y%checkEvery != 0 {
		return nil
	}
	return ctx.Err()
}

// Luma of an opaque RGBA pixel by ITU-R BT.601 (Y = 0.299 R + 0.587 G + 0.114 B), in 16.16 fixed point.
func luma(r, g, b uint8) uint8 {
	return uint8((19595*uint32(r) + 38470*uint32(g) + 7471*uint32(b) + 1<<15) >> 16) //nolint:gosec // weights sum to 65536
}

func GrayOf(ctx context.Context, m *image.RGBA) (*Gray, error) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	g := NewGray(w, h)
	for y := range h {
		if err := check(ctx, y); err != nil {
			return nil, err
		}
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		out := g.Pix[y*w : (y+1)*w]
		for x := range out {
			p := row[4*x : 4*x+3 : 4*x+3]
			out[x] = luma(p[0], p[1], p[2])
		}
	}
	return g, nil
}

func Factor(w, h, side int) int {
	return max(1, (max(w, h)+side-1)/side)
}

func Shrink(ctx context.Context, g *Gray, f int) (*Gray, error) {
	if f == 1 {
		return g, nil
	}
	w, h := (g.W+f-1)/f, (g.H+f-1)/f
	out := NewGray(w, h)
	sum := make([]uint32, w)
	cnt := make([]uint32, w)
	for by := range h {
		if err := check(ctx, by); err != nil {
			return nil, err
		}
		clear(sum)
		clear(cnt)
		for y := by * f; y < min(g.H, (by+1)*f); y++ {
			row := g.Pix[y*g.W : (y+1)*g.W]
			for i := range w {
				for _, v := range row[i*f : min(g.W, (i+1)*f)] {
					sum[i] += uint32(v)
				}
				cnt[i] += uint32(min(g.W, (i+1)*f) - i*f) //nolint:gosec // a block's width
			}
		}
		o := out.Pix[by*w : (by+1)*w]
		for i := range o {
			o[i] = uint8((sum[i] + cnt[i]/2) / cnt[i]) //nolint:gosec // a mean of bytes
		}
	}
	return out, nil
}

func ShrinkRGBA(ctx context.Context, m *image.RGBA, f int) (*image.RGBA, error) {
	sw, sh := m.Rect.Dx(), m.Rect.Dy()
	if f == 1 {
		return m, nil
	}
	w, h := (sw+f-1)/f, (sh+f-1)/f
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sum := make([]uint32, 3*w)
	cnt := make([]uint32, w)
	for by := range h {
		if err := check(ctx, by); err != nil {
			return nil, err
		}
		clear(sum)
		clear(cnt)
		for y := by * f; y < min(sh, (by+1)*f); y++ {
			row := m.Pix[y*m.Stride : y*m.Stride+4*sw]
			for i := range w {
				var r, g, b uint32
				block := row[4*i*f : 4*min(sw, (i+1)*f)]
				for k := 0; k < len(block); k += 4 {
					r += uint32(block[k])
					g += uint32(block[k+1])
					b += uint32(block[k+2])
				}
				sum[3*i] += r
				sum[3*i+1] += g
				sum[3*i+2] += b
				cnt[i] += uint32(len(block) / 4) //nolint:gosec // a block's width
			}
		}
		o := out.Pix[by*out.Stride : by*out.Stride+4*w]
		for i := range w {
			c := cnt[i]
			o[4*i] = uint8((sum[3*i] + c/2) / c)     //nolint:gosec // a mean of bytes
			o[4*i+1] = uint8((sum[3*i+1] + c/2) / c) //nolint:gosec // a mean of bytes
			o[4*i+2] = uint8((sum[3*i+2] + c/2) / c) //nolint:gosec // a mean of bytes
			o[4*i+3] = 0xFF
		}
	}
	return out, nil
}

func (g *Gray) Histogram() [256]int {
	var hist [256]int
	for _, v := range g.Pix {
		hist[v]++
	}
	return hist
}

func Percentile(hist *[256]int, p float64) int {
	total := 0
	for _, n := range hist {
		total += n
	}
	need := int(math.Ceil(p / 100 * float64(total)))
	acc := 0
	for v, n := range hist {
		acc += n
		if acc >= need && acc > 0 {
			return v
		}
	}
	return 255
}

func clamp8(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}

func Paper(m *image.RGBA) [3]uint8 {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	var hist [256]int
	for y := range h {
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			hist[luma(row[4*x], row[4*x+1], row[4*x+2])]++
		}
	}
	cut := Percentile(&hist, 90)
	var s [3]float64
	n := 0.0
	for y := range h {
		row := m.Pix[y*m.Stride : y*m.Stride+4*w]
		for x := range w {
			p := row[4*x : 4*x+3 : 4*x+3]
			if int(luma(p[0], p[1], p[2])) >= cut {
				s[0] += float64(p[0])
				s[1] += float64(p[1])
				s[2] += float64(p[2])
				n++
			}
		}
	}
	if n == 0 {
		return [3]uint8{255, 255, 255}
	}
	return [3]uint8{clamp8(s[0] / n), clamp8(s[1] / n), clamp8(s[2] / n)}
}

func Fill(m *image.RGBA, g *Gray) {
	for y := range g.H {
		row := m.Pix[y*m.Stride : y*m.Stride+4*g.W]
		for x, v := range g.Pix[y*g.W : (y+1)*g.W] {
			row[4*x], row[4*x+1], row[4*x+2], row[4*x+3] = v, v, v, 0xFF
		}
	}
}

func RGBAOf(g *Gray) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, g.W, g.H))
	for i, v := range g.Pix {
		out.Pix[4*i], out.Pix[4*i+1], out.Pix[4*i+2], out.Pix[4*i+3] = v, v, v, 0xFF
	}
	return out
}
