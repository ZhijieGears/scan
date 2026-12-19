package main

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"math"
	"math/rand/v2"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// The fonts are subsets of Noto Sans Arabic and Noto Sans Devanagari (Debian fonts-noto-core 20201225) and of
// Noto Sans CJK JP (Debian fonts-noto-cjk 20240730) to the characters of fonts/*.txt, made with fonttools 4.61.1
// pyftsubset --layout-features='*'; SIL Open Font License 1.1 (fonts/OFL.txt). Latin text is set in Go Regular.
//
//go:embed fonts
var fonts embed.FS

const latinText = "Deskew works for any script laid out in lines of text. A scanned page may be turned a little, " +
	"a photo of a page is seen in perspective, with shadows, glare and the fingers that held it. Each step " +
	"is measured against a page whose ink is known exactly, rendered from the outlines of its glyphs. "

func face(name string) *font.Face {
	var b []byte
	if name == "latin" {
		b = goregular.TTF
	} else {
		file := map[string]string{"arabic": "NotoSansArabic-subset.ttf", "devanagari": "NotoSansDevanagari-subset.ttf", "cjk": "NotoSansCJK-subset.otf"}[name]
		var err error
		if b, err = fonts.ReadFile("fonts/" + file); err != nil {
			panic(err)
		}
	}
	f, err := font.ParseTTF(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	return f
}

func text(name string) []rune {
	if name == "latin" {
		return []rune(latinText)
	}
	b, err := fonts.ReadFile("fonts/" + name + ".txt")
	if err != nil {
		panic(err)
	}
	return []rune(string(b) + " ")
}

type oneFace struct{ f *font.Face }

func (o oneFace) ResolveFace(rune) *font.Face { return o.f }

// seg is a path segment in page coordinates: op 0 move, 1 line, 2 quad, 3 cube.
type seg struct {
	op  int
	pts [3]Point
}

type Point struct{ X, Y float64 }

// glyphs shapes the script's text at size pixels and returns its glyphs as (outline, advance) in visual order.
type glyph struct {
	segs    []seg
	advance float64
}

func shape(name string, size float64) []glyph {
	f := face(name)
	t := text(name)
	in := shaping.Input{Text: t, RunEnd: len(t), Direction: di.DirectionLTR, Face: f, Size: fixed.Int26_6(size * 64)}
	var sg shaping.Segmenter
	var sh shaping.HarfbuzzShaper
	var runs []shaping.Output
	for _, r := range sg.Split(in, oneFace{f}) {
		runs = append(runs, sh.Shape(r))
	}
	scale := size / float64(f.Upem())
	var out []glyph
	for _, r := range runs {
		for _, g := range r.Glyphs {
			gl := glyph{advance: float64(g.Advance) / 64}
			ox, oy := float64(g.XOffset)/64, -float64(g.YOffset)/64
			o, ok := r.Face.GlyphDataOutline(g.GlyphID)
			if ok {
				for _, s := range o.Segments {
					var sgm seg
					n := 1
					switch s.Op {
					case opentype.SegmentOpMoveTo:
						sgm.op = 0
					case opentype.SegmentOpLineTo:
						sgm.op = 1
					case opentype.SegmentOpQuadTo:
						sgm.op, n = 2, 2
					case opentype.SegmentOpCubeTo:
						sgm.op, n = 3, 3
					}
					for k := range n {
						sgm.pts[k] = Point{ox + float64(s.Args[k].X)*scale, oy - float64(s.Args[k].Y)*scale}
					}
					gl.segs = append(gl.segs, sgm)
				}
			}
			out = append(out, gl)
		}
	}
	return out
}

// page is a document page in page coordinates: paper, and ink as glyph outlines and rectangles.
type page struct {
	w, h float64
	ink  [][]seg
}

func (p *page) add(g glyph, x, y float64) {
	s := make([]seg, len(g.segs))
	for i, v := range g.segs {
		s[i] = v
		for k := range 3 {
			s[i].pts[k] = Point{v.pts[k].X + x, v.pts[k].Y + y}
		}
	}
	p.ink = append(p.ink, s)
}

func (p *page) rect(x0, y0, x1, y1 float64) {
	p.ink = append(p.ink, []seg{{op: 0, pts: [3]Point{{x0, y0}}}, {op: 1, pts: [3]Point{{x1, y0}}}, {op: 1, pts: [3]Point{{x1, y1}}}, {op: 1, pts: [3]Point{{x0, y1}}}})
}

// textPage lays the script's text in horizontal lines (right-aligned for arabic) or, with vertical, in columns
// from right to left, inside margin, and adds a heading bar unless bare.
func textPage(w, h float64, name string, size, margin float64, vertical bool) *page {
	p := &page{w: w, h: h}
	gs := shape(name, size)
	lead := size * 1.6
	i := 0
	next := func() glyph {
		g := gs[i%len(gs)]
		i++
		return g
	}
	if vertical {
		for x := w - margin - size; x >= margin; x -= lead {
			for y := margin + size; y <= h-margin; y += size * 1.05 {
				p.add(next(), x, y)
			}
		}
		return p
	}
	for y := margin + size; y <= h-margin; y += lead {
		var line []glyph
		width := 0.0
		for width < w-2*margin {
			g := next()
			if width+g.advance > w-2*margin {
				i--
				break
			}
			line = append(line, g)
			width += g.advance
		}
		x := margin
		if name == "arabic" {
			x = w - margin - width
		}
		for _, g := range line {
			p.add(g, x, y)
			x += g.advance
		}
	}
	return p
}

// rasterize gives the coverage of the paths mapped by T on a w by h image.
func rasterize(paths [][]seg, w, h int, T func(Point) Point) *image.Alpha {
	r := vector.NewRasterizer(w, h)
	pt := func(p Point) (float32, float32) {
		q := T(p)
		return float32(q.X), float32(q.Y)
	}
	for _, path := range paths {
		for _, s := range path {
			switch s.op {
			case 0:
				r.ClosePath()
				r.MoveTo(pt(s.pts[0]))
			case 1:
				r.LineTo(pt(s.pts[0]))
			case 2:
				x1, y1 := pt(s.pts[0])
				x2, y2 := pt(s.pts[1])
				r.QuadTo(x1, y1, x2, y2)
			case 3:
				x1, y1 := pt(s.pts[0])
				x2, y2 := pt(s.pts[1])
				x3, y3 := pt(s.pts[2])
				r.CubeTo(x1, y1, x2, y2, x3, y3)
			}
		}
		r.ClosePath()
	}
	a := image.NewAlpha(image.Rect(0, 0, w, h))
	r.Draw(a, a.Rect, image.Opaque, image.Point{})
	return a
}

type rgb [3]float64

// look is how a page appears: its paper, its ink and the light on it as a factor over page coordinates.
type look struct {
	paper, ink rgb
	light      func(p Point) float64
}

func even(Point) float64 { return 1 }

// photo draws the page mapped by T over a background on a w by h image; inv maps image points back to page
// coordinates for the light.
func photo(pg *page, lk look, w, h int, T, inv func(Point) Point, bg func(x, y int) rgb) *image.RGBA {
	border := rasterize([][]seg{{
		{op: 0, pts: [3]Point{{0, 0}}}, {op: 1, pts: [3]Point{{pg.w, 0}}}, {op: 1, pts: [3]Point{{pg.w, pg.h}}}, {op: 1, pts: [3]Point{{0, pg.h}}},
	}}, w, h, T)
	ink := rasterize(pg.ink, w, h, T)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			b := bg(x, y)
			a := float64(border.Pix[y*w+x]) / 255
			k := float64(ink.Pix[y*w+x]) / 255
			l := lk.light(inv(Point{float64(x) + 0.5, float64(y) + 0.5}))
			for c := range 3 {
				surface := lk.paper[c]*(1-k) + lk.ink[c]*k
				v := b[c]*(1-a) + surface*l*a
				out.Pix[y*out.Stride+4*x+c] = clamp(v)
			}
			out.Pix[y*out.Stride+4*x+3] = 255
		}
	}
	return out
}

func clamp(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(math.Round(v))
}

func flat(c rgb) func(int, int) rgb { return func(int, int) rgb { return c } }

// wood is a background of stripes with grain, from a fixed seed.
func wood(seed uint64) func(x, y int) rgb {
	r := rand.New(rand.NewPCG(seed, 1))
	phase := make([]float64, 64)
	for i := range phase {
		phase[i] = r.Float64() * 2 * math.Pi
	}
	return func(x, y int) rgb {
		v := 0.0
		for i := 1; i <= 4; i++ {
			v += math.Sin(float64(y)*0.05*float64(i)+float64(x)*0.004+phase[i]) / float64(i)
		}
		base := 95 + 18*v
		return rgb{base * 1.25, base * 0.9, base * 0.6}
	}
}

// truthMask is the ink of the page at its own size: 0 where at least half of a pixel is covered, else 255.
func truthMask(pg *page) *image.Gray {
	w, h := int(pg.w), int(pg.h)
	a := rasterize(pg.ink, w, h, func(p Point) Point { return p })
	g := image.NewGray(image.Rect(0, 0, w, h))
	for i, v := range a.Pix {
		if v < 128 {
			g.Pix[i] = 255
		}
	}
	return g
}

// camera maps the page plane through a pinhole camera: the page, centred on the optical axis at distance d,
// turned by tilt about its horizontal axis, by yaw about its vertical axis and by roll in its plane (degrees),
// projected with focal length f onto a w by h image whose principal point is its centre, then moved by (dx, dy).
type camera struct {
	tilt, yaw, roll, d, f, dx, dy float64
	w, h                          int
}

func (c camera) homography(pg *page) [9]float64 {
	rad := math.Pi / 180
	ct, st := math.Cos(c.tilt*rad), math.Sin(c.tilt*rad)
	cy, sy := math.Cos(c.yaw*rad), math.Sin(c.yaw*rad)
	cr, sr := math.Cos(c.roll*rad), math.Sin(c.roll*rad)
	// R = Rx(tilt) Ry(yaw) Rz(roll); a page point (x, y, 0) relative to the page centre goes to R (x, y, 0) + (0, 0, d).
	rz := [3][3]float64{{cr, -sr, 0}, {sr, cr, 0}, {0, 0, 1}}
	ry := [3][3]float64{{cy, 0, sy}, {0, 1, 0}, {-sy, 0, cy}}
	rx := [3][3]float64{{1, 0, 0}, {0, ct, -st}, {0, st, ct}}
	mul := func(a, b [3][3]float64) [3][3]float64 {
		var o [3][3]float64
		for i := range 3 {
			for j := range 3 {
				for k := range 3 {
					o[i][j] += a[i][k] * b[k][j]
				}
			}
		}
		return o
	}
	R := mul(rx, mul(ry, rz))
	u0, v0 := float64(c.w)/2+c.dx, float64(c.h)/2+c.dy
	// Columns of [r1 r2 t] times K, with the page centre at the origin of page coordinates.
	cx, cyy := pg.w/2, pg.h/2
	var H [9]float64
	for i := range 3 {
		r1, r2, t := R[i][0], R[i][1], 0.0
		if i == 2 {
			t = c.d
		}
		t -= r1*cx + r2*cyy
		H[i*3], H[i*3+1], H[i*3+2] = r1, r2, t
	}
	for j := range 3 {
		a, b, z := H[j], H[3+j], H[6+j]
		H[j] = c.f*a + u0*z
		H[3+j] = c.f*b + v0*z
	}
	return H
}

func apply(H [9]float64) func(Point) Point {
	return func(p Point) Point {
		w := H[6]*p.X + H[7]*p.Y + H[8]
		return Point{(H[0]*p.X + H[1]*p.Y + H[2]) / w, (H[3]*p.X + H[4]*p.Y + H[5]) / w}
	}
}

func invert(H [9]float64) [9]float64 {
	a, b, c, d, e, f, g, h, i := H[0], H[1], H[2], H[3], H[4], H[5], H[6], H[7], H[8]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	return [9]float64{
		(e*i - f*h) / det, (c*h - b*i) / det, (b*f - c*e) / det,
		(f*g - d*i) / det, (a*i - c*g) / det, (c*d - a*f) / det,
		(d*h - e*g) / det, (b*g - a*h) / det, (a*e - b*d) / det,
	}
}

// turn maps page coordinates onto a canvas of the page turned by deg counter-clockwise on the screen about its
// centre, the canvas grown to keep every corner.
func turn(pg *page, deg float64) (func(Point) Point, func(Point) Point, int, int) {
	c, s := math.Cos(deg*math.Pi/180), math.Sin(deg*math.Pi/180)
	w := math.Abs(pg.w*c) + math.Abs(pg.h*s)
	h := math.Abs(pg.w*s) + math.Abs(pg.h*c)
	W, Hh := int(math.Ceil(w)), int(math.Ceil(h))
	ox, oy := float64(W)/2, float64(Hh)/2
	fwd := func(p Point) Point {
		dx, dy := p.X-pg.w/2, p.Y-pg.h/2
		return Point{ox + dx*c + dy*s, oy - dx*s + dy*c}
	}
	back := func(p Point) Point {
		dx, dy := p.X-ox, p.Y-oy
		return Point{pg.w/2 + dx*c - dy*s, pg.h/2 + dx*s + dy*c}
	}
	return fwd, back, W, Hh
}

func gray(m *image.RGBA) *image.Gray {
	g := image.NewGray(m.Rect)
	for i := range len(g.Pix) {
		p := m.Pix[4*i : 4*i+3]
		g.Pix[i] = clamp(0.299*float64(p[0]) + 0.587*float64(p[1]) + 0.114*float64(p[2]))
	}
	return g
}

func toRGBA(g *image.Gray) *image.RGBA {
	m := image.NewRGBA(g.Rect)
	for i, v := range g.Pix {
		m.Pix[4*i], m.Pix[4*i+1], m.Pix[4*i+2], m.Pix[4*i+3] = v, v, v, 255
	}
	return m
}

// gaussBlur convolves each channel with a Gaussian of sigma pixels, repeating the edges.
func gaussBlur(m *image.RGBA, sigma float64) *image.RGBA {
	r := int(math.Ceil(3 * sigma))
	k := make([]float64, 2*r+1)
	s := 0.0
	for i := -r; i <= r; i++ {
		k[i+r] = math.Exp(-float64(i*i) / (2 * sigma * sigma))
		s += k[i+r]
	}
	for i := range k {
		k[i] /= s
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	tmp := make([]float64, 4*w*h)
	for y := range h {
		for x := range w {
			for c := range 3 {
				v := 0.0
				for i := -r; i <= r; i++ {
					xx := min(w-1, max(0, x+i))
					v += k[i+r] * float64(m.Pix[y*m.Stride+4*xx+c])
				}
				tmp[4*(y*w+x)+c] = v
			}
		}
	}
	out := image.NewRGBA(m.Rect)
	for y := range h {
		for x := range w {
			for c := range 3 {
				v := 0.0
				for i := -r; i <= r; i++ {
					yy := min(h-1, max(0, y+i))
					v += k[i+r] * tmp[4*(yy*w+x)+c]
				}
				out.Pix[y*out.Stride+4*x+c] = clamp(v)
			}
			out.Pix[y*out.Stride+4*x+3] = 255
		}
	}
	return out
}

// noise adds Gaussian noise of sigma levels, the same to each channel, from a fixed seed.
func noise(m *image.RGBA, sigma float64, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 2))
	for i := 0; i < len(m.Pix); i += 4 {
		n := r.NormFloat64() * sigma
		for c := range 3 {
			m.Pix[i+c] = clamp(float64(m.Pix[i+c]) + n)
		}
	}
}

// saltPepper turns a share of the pixels black or white, from a fixed seed.
func saltPepper(m *image.RGBA, share float64, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 3))
	for i := 0; i < len(m.Pix); i += 4 {
		if r.Float64() < share {
			v := uint8(0)
			if r.Float64() < 0.5 {
				v = 255
			}
			m.Pix[i], m.Pix[i+1], m.Pix[i+2] = v, v, v
		}
	}
}

// glare brightens the image by a Gaussian highlight of white light: amplitude levels at (cx, cy), radii rx, ry.
func glare(m *image.RGBA, cx, cy, rx, ry, amplitude float64) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	for y := range h {
		for x := range w {
			dx, dy := (float64(x)+0.5-cx)/rx, (float64(y)+0.5-cy)/ry
			a := amplitude * math.Exp(-(dx*dx+dy*dy)/2)
			for c := range 3 {
				i := y*m.Stride + 4*x + c
				m.Pix[i] = clamp(float64(m.Pix[i]) + a)
			}
		}
	}
}

// finger draws a capsule of skin colour from (x0, y0) to (x1, y1), radius r, with soft shading.
func finger(m *image.RGBA, x0, y0, x1, y1, r float64) {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	skin := rgb{205, 150, 120}
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	for y := range h {
		for x := range w {
			px, py := float64(x)+0.5, float64(y)+0.5
			t := math.Max(0, math.Min(1, ((px-x0)*dx+(py-y0)*dy)/l2))
			d := math.Hypot(px-(x0+t*dx), py-(y0+t*dy))
			if d > r+0.5 {
				continue
			}
			a := math.Min(1, r+0.5-d)
			shade := 0.75 + 0.25*math.Sqrt(math.Max(0, 1-(d/r)*(d/r)))
			for c := range 3 {
				i := y*m.Stride + 4*x + c
				m.Pix[i] = clamp(float64(m.Pix[i])*(1-a) + skin[c]*shade*a)
			}
		}
	}
}

func rgbaColor(c rgb) color.RGBA { return color.RGBA{clamp(c[0]), clamp(c[1]), clamp(c[2]), 255} }
