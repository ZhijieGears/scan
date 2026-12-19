package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	scanLook  = look{paper: rgb{246, 245, 242}, ink: rgb{28, 28, 32}, light: even}
	photoLook = look{paper: rgb{214, 209, 198}, ink: rgb{38, 36, 40}, light: func(p Point) float64 { return 0.9 + 0.12*p.X/300 - 0.05*p.Y/400 }}
)

func identity(p Point) Point { return p }

// scanOf is a flatbed scan of pg: the page fills the image.
func scanOf(pg *page, lk look) *image.RGBA {
	return photo(pg, lk, int(pg.w), int(pg.h), identity, identity, flat(lk.paper))
}

// turnedScan is a scan of pg turned by deg, the canvas around it the scanner's white lid.
func turnedScan(pg *page, deg float64) *image.RGBA {
	fwd, back, w, h := turn(pg, deg)
	return photo(pg, scanLook, w, h, fwd, back, flat(rgb{250, 250, 250}))
}

func canvas(w, h, deg float64) (float64, float64) {
	c, s := math.Abs(math.Cos(deg*math.Pi/180)), math.Abs(math.Sin(deg*math.Pi/180))
	return math.Ceil(w*c + h*s), math.Ceil(w*s + h*c)
}

func pageResult(fields obj) obj {
	out := obj{"page": 1, "valid": true, "problems": []any{}}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

func valid(input string, pages ...obj) obj {
	ps := make([]any, len(pages))
	for i, p := range pages {
		ps[i] = p
	}
	return obj{"valid": true, "problems": []any{}, "input": input, "pages": ps}
}

func item(note, value string, params obj, want obj) obj {
	c := obj{"note": note, "source": "reference", "value": value}
	if params != nil {
		c["params"] = params
	}
	for k, v := range want {
		c[k] = v
	}
	return c
}

type shot struct {
	pg      *page
	img     *image.RGBA
	corners [4]Point
	H       [9]float64
}

// photographed is pg through cam over bg; the corners are where the camera puts the page's corners.
func photographed(pg *page, lk look, cam camera, bg func(x, y int) rgb) shot {
	H := cam.homography(pg)
	T, inv := apply(H), apply(invert(H))
	img := photo(pg, lk, cam.w, cam.h, T, inv, bg)
	var q [4]Point
	for i, p := range [4]Point{{0, 0}, {pg.w, 0}, {pg.w, pg.h}, {0, pg.h}} {
		q[i] = T(p)
	}
	return shot{pg: pg, img: img, corners: q, H: H}
}

// rectSize is the rectangle a crop of the shot gives: the height the longer of its left and right sides, the
// width from the page's own aspect ratio (contract/openapi.yaml, CropStep).
func (s shot) rectSize() (float64, float64) {
	h := math.Max(math.Hypot(s.corners[0].X-s.corners[3].X, s.corners[0].Y-s.corners[3].Y),
		math.Hypot(s.corners[1].X-s.corners[2].X, s.corners[1].Y-s.corners[2].Y))
	return math.Round(h * s.pg.w / s.pg.h), math.Round(h)
}

// flatTruth is the page as a crop should give it, at w by h.
func flatTruth(pg *page, lk look, w, h int) *image.RGBA {
	sx, sy := float64(w)/pg.w, float64(h)/pg.h
	return photo(pg, lk, w, h, func(p Point) Point { return Point{p.X * sx, p.Y * sy} },
		func(p Point) Point { return Point{p.X / sx, p.Y / sy} }, flat(lk.paper))
}

func photoPage() *page { return textPage(300, 400, "latin", 9, 24, false) }

const pw, ph = 300.0, 400.0

// pinhole is a camera at the distance that makes the page about 60 % of a 480 by 640 image.
func pinhole(tilt, yaw, roll float64) camera {
	return camera{tilt: tilt, yaw: yaw, roll: roll, d: 1000, f: 1000 * 0.62 * 480 / pw, w: 480, h: 640}
}

func otsuRef(g *image.Gray) int {
	var hist [256]float64
	for _, v := range g.Pix {
		hist[v]++
	}
	n := float64(len(g.Pix))
	var sumAll float64
	for v, c := range hist {
		sumAll += float64(v) * c
	}
	best, at := -1.0, 0
	var w0, s0 float64
	for t := range 255 {
		w0 += hist[t]
		s0 += float64(t) * hist[t]
		if w0 == 0 || w0 == n {
			continue
		}
		m0, m1 := s0/w0, (sumAll-s0)/(n-w0)
		if v := w0 * (n - w0) * (m0 - m1) * (m0 - m1); v > best {
			best, at = v, t
		}
	}
	return at
}

func percentileRef(g *image.Gray, p float64) float64 {
	var hist [256]int
	for _, v := range g.Pix {
		hist[v]++
	}
	need := int(math.Ceil(p / 100 * float64(len(g.Pix))))
	acc := 0
	for v, c := range hist {
		acc += c
		if acc >= need && acc > 0 {
			return float64(v)
		}
	}
	return 255
}

func processCases() []any {
	var cs []any
	deskew := func(note, script string, vertical bool, deg float64, want obj) {
		pg := textPage(420, 560, script, 11, 32, vertical)
		img := turnedScan(pg, deg)
		w, h := canvas(float64(img.Rect.Dx()), float64(img.Rect.Dy()), want["angle"].(float64))
		res := obj{"applied": true, "angle": near(want["angle"].(float64), 0.1), "confidence": within(0.3, 1), "lines": want["lines"]}
		cs = append(cs, item(note, pngB64(gray(img)), obj{"deskew": obj{}}, valid("png", pageResult(obj{
			"deskew": res, "image": imageCheck("png", near(w, 2), near(h, 2)),
		}))))
	}
	deskew("deskew: Latin scan turned 6.5°", "latin", false, 6.5, obj{"angle": 6.5, "lines": "horizontal"})
	deskew("deskew: Latin scan turned −3.2°", "latin", false, -3.2, obj{"angle": -3.2, "lines": "horizontal"})
	deskew("deskew: CJK scan turned 12°", "cjk", false, 12, obj{"angle": 12.0, "lines": "horizontal"})
	deskew("deskew: Arabic scan turned −8°", "arabic", false, -8, obj{"angle": -8.0, "lines": "horizontal"})
	deskew("deskew: Devanagari scan turned 25°", "devanagari", false, 25, obj{"angle": 25.0, "lines": "horizontal"})
	deskew("deskew: Latin scan turned 40°", "latin", false, 40, obj{"angle": 40.0, "lines": "horizontal"})
	deskew("deskew: vertical CJK columns turned 4°", "cjk", true, 4, obj{"angle": 4.0, "lines": "vertical"})
	deskew("deskew: Latin page turned by a quarter and 3°", "latin", false, 93, obj{"angle": 3.0, "lines": "vertical"})

	straight := textPage(420, 560, "latin", 11, 32, false)
	cs = append(cs, item("deskew: a straight page is left alone (below min_angle)", pngB64(gray(scanOf(straight, scanLook))),
		obj{"deskew": obj{"min_angle": 0.2}}, valid("png", pageResult(obj{
			"deskew": obj{"applied": false, "angle": near(0, 0.1), "confidence": within(0.3, 1), "lines": "horizontal"},
			"image":  imageCheck("png", exactly(420), exactly(560)),
		}))))
	blank := &page{w: 420, h: 560}
	cs = append(cs, item("deskew: a blank page has no skew to measure", pngB64(gray(scanOf(blank, scanLook))),
		obj{"deskew": obj{}}, valid("png", pageResult(obj{
			"deskew": obj{"applied": false, "angle": 0, "confidence": 0, "lines": "horizontal"},
			"image":  imageCheck("png", exactly(420), exactly(560)),
		}))))

	// Perspective correction.
	sh := photographed(photoPage(), photoLook, pinhole(28, -12, 6), wood(7))
	noise(sh.img, 2, 11)
	w, h := sh.rectSize()
	truth := flatTruth(sh.pg, photoLook, int(w), int(h))
	given := make([]any, 4)
	for i, p := range sh.corners {
		given[i] = obj{"x": round(p.X, 2), "y": round(p.Y, 2)}
	}
	photoB64 := jpegB64(sh.img, 92)
	cs = append(cs, item("crop: perspective from the corners given", photoB64, obj{"crop": obj{"corners": given}}, valid("jpeg", pageResult(obj{
		"crop":  obj{"applied": true, "found": obj{"found": true, "corners": corners(sh.corners, 0.01), "confidence": 1}},
		"image": withRef(imageCheck("png", near(w, 0.02*w), near(h, 2)), truth, "psnr", 22),
	}))))
	cs = append(cs, item("crop: perspective from the corners found", photoB64, obj{"crop": obj{}}, valid("jpeg", pageResult(obj{
		"crop":  obj{"applied": true, "found": obj{"found": true, "corners": corners(sh.corners, 6), "confidence": within(0.5, 1)}},
		"image": withRef(imageCheck("png", near(w, 0.03*w), near(h, 6)), truth, "psnr", 18),
	}))))
	cs = append(cs, item("crop: the size given replaces the size found", photoB64, obj{"crop": obj{"corners": given, "width": 210, "height": 297}}, valid("jpeg", pageResult(obj{
		"crop":  obj{"applied": true, "found": obj{"found": true, "corners": corners(sh.corners, 0.01), "confidence": 1}},
		"image": withRef(imageCheck("png", exactly(210), exactly(297)), flatTruth(sh.pg, photoLook, 210, 297), "psnr", 22),
	}))))
	scanned := scanOf(textPage(420, 560, "latin", 11, 32, false), scanLook)
	cs = append(cs, item("crop: a flatbed scan has no page boundary, so it is left whole", pngB64(gray(scanned)), obj{"crop": obj{}}, valid("png", pageResult(obj{
		"crop":  obj{"applied": false, "found": obj{"found": false, "confidence": 0, "reason": "no_boundary"}},
		"image": imageCheck("png", exactly(420), exactly(560)),
	}))))

	// Binarisation against the ink of the page.
	bin := textPage(420, 560, "latin", 18, 32, false)
	mask := truthMask(bin)
	evenScan := scanOf(bin, scanLook)
	noise(evenScan, 6, 21)
	g := gray(evenScan)
	evenB64 := jpegB64(g, 90)
	cs = append(cs, item("binarize: otsu on an evenly lit scan", evenB64, obj{"binarize": obj{"method": "otsu"}}, valid("jpeg", pageResult(obj{
		"binarize": obj{"method": "otsu", "threshold": near(float64(otsuRef(decodedGray(jpegB64(g, 90)))), 2)},
		"image":    withRef(imageCheck("png", exactly(420), exactly(560)), mask, "fmeasure", refMin("binarize: otsu on an evenly lit scan", mask)),
	}))))
	uneven := look{paper: rgb{240, 238, 232}, ink: rgb{30, 30, 34}, light: func(p Point) float64 {
		return 0.55 + 0.45*math.Min(1, math.Hypot(p.X-420, p.Y-560)/500)
	}}
	unevenScan := scanOf(bin, uneven)
	noise(unevenScan, 4, 22)
	ug := gray(unevenScan)
	unevenB64 := jpegB64(ug, 90)
	cs = append(cs, item("binarize: sauvola under uneven light", unevenB64, obj{"binarize": obj{}}, valid("jpeg", pageResult(obj{
		"binarize": obj{"method": "sauvola", "window": 15, "k": 0.2},
		"image":    withRef(imageCheck("png", exactly(420), exactly(560)), mask, "fmeasure", refMin("binarize: sauvola under uneven light", mask)),
	}))))
	faint := look{paper: rgb{200, 200, 200}, ink: rgb{150, 150, 150}, light: even}
	faintScan := scanOf(bin, faint)
	noise(faintScan, 3, 23)
	faintB64 := jpegB64(gray(faintScan), 90)
	cs = append(cs, item("binarize: wolf on a faint, low-contrast page", faintB64, obj{"binarize": obj{"method": "wolf", "window": 25}}, valid("jpeg", pageResult(obj{
		"binarize": obj{"method": "wolf", "window": 25, "k": 0.5},
		"image":    withRef(imageCheck("png", exactly(420), exactly(560)), mask, "fmeasure", refMin("binarize: wolf on a faint, low-contrast page", mask)),
	}))))
	shadowed := look{paper: rgb{236, 232, 224}, ink: rgb{30, 30, 34}, light: func(p Point) float64 {
		// A soft-edged shadow across the lower left of the page, as of a phone held over it.
		d := (p.X + p.Y - 520) / 40
		return 1 - 0.5/(1+math.Exp(-d))
	}}
	shadowScan := scanOf(bin, shadowed)
	noise(shadowScan, 3, 24)
	shadowB64 := jpegB64(shadowScan, 90)
	cs = append(cs, item("shadow and binarize: a shadow over half the page", shadowB64, obj{"shadow": obj{}, "binarize": obj{"method": "otsu"}}, valid("jpeg", pageResult(obj{
		"binarize": obj{"method": "otsu", "threshold": within(0, 255)},
		"image":    withRef(imageCheck("png", exactly(420), exactly(560)), mask, "fmeasure", oracleMin(shadowB64, shadowed, mask, 0.05)),
	}))))
	normal := look{paper: rgb{255, 255, 255}, ink: rgb{30 * 255 / 236.0, 30 * 255 / 232.0, 34 * 255 / 224.0}, light: even}
	cs = append(cs, item("shadow: the paper becomes white and the shadow goes", shadowB64, obj{"shadow": obj{}}, valid("jpeg", pageResult(obj{
		"image": withRef(imageCheck("png", exactly(420), exactly(560)), scanOf(bin, normal), "psnr", 24),
	}))))

	// Denoising and contrast.
	clean := scanOf(bin, scanLook)
	specks := scanOf(bin, scanLook)
	saltPepper(specks, 0.04, 25)
	cs = append(cs, item("denoise: salt-and-pepper noise on 4 % of the pixels", pngB64(gray(specks)), obj{"denoise": obj{}}, valid("png", pageResult(obj{
		"image": withRef(imageCheck("png", exactly(420), exactly(560)), reference("OpenCV", "denoise: salt-and-pepper noise on 4 % of the pixels"), "exact", 1),
	}))))
	dull := look{paper: rgb{190, 190, 190}, ink: rgb{110, 110, 110}, light: even}
	dg := gray(scanOf(bin, dull))
	lo, hi := percentileRef(dg, 1), percentileRef(dg, 99)
	stretched := image.NewGray(dg.Rect)
	for i, v := range dg.Pix {
		stretched.Pix[i] = clamp((float64(v) - lo) * 255 / (hi - lo))
	}
	cs = append(cs, item("enhance: stretch maps the 1st and 99th percentiles to black and white", pngB64(dg), obj{"enhance": obj{}}, valid("png", pageResult(obj{
		"image": withRef(imageCheck("png", exactly(420), exactly(560)), stretched, "psnr", 50),
	}))))

	cs = append(cs, item("enhance: clahe", pngB64(dg), obj{"enhance": obj{"method": "clahe"}}, valid("png", pageResult(obj{
		"image": withRef(imageCheck("png", exactly(420), exactly(560)), reference("OpenCV", "enhance: clahe"), "psnr", 30),
	}))))

	// Quarter turns, output format, pages and problems.
	g = gray(clean)
	turned := image.NewGray(image.Rect(0, 0, 560, 420))
	for y := range 560 {
		for x := range 420 {
			turned.Pix[x*560+(559-y)] = g.Pix[y*420+x]
		}
	}
	cs = append(cs, item("rotate: a quarter turn clockwise", pngB64(g), obj{"rotate": 90}, valid("png", pageResult(obj{
		"image": withRef(imageCheck("png", exactly(560), exactly(420)), turned, "exact", 0),
	}))))
	cs = append(cs, item("output: jpeg", pngB64(g), obj{"output": obj{"format": "jpeg", "quality": 90}}, valid("png", pageResult(obj{
		"image": withRef(imageCheck("jpeg", exactly(420), exactly(560)), g, "psnr", 30),
	}))))
	cs = append(cs, item("pages: a page the file does not have", pngB64(g), obj{"pages": []int{2}}, obj{
		"valid": false, "problems": []any{}, "input": "png", "pages": []any{obj{"page": 2, "valid": false, "problems": []any{"page"}}},
	}))
	cs = append(cs, item("problems: not an image", base64.StdEncoding.EncodeToString([]byte("not an image at all")), nil, obj{
		"valid": false, "problems": []any{"format"}, "pages": []any{},
	}))
	cs = append(cs, item("problems: a PNG header declaring 60000 by 60000 pixels", hugePNG(), nil, obj{
		"valid": false, "problems": []any{"pixels"}, "pages": []any{},
	}))
	return cs
}

// hugePNG is a valid PNG of 60000 by 60000 white pixels compressed to a few kilobytes: its header is over the
// default limits, so it is refused before decoding.
func hugePNG() string {
	var b bytes.Buffer
	m := image.NewGray(image.Rect(0, 0, 8, 8))
	if err := png.Encode(&b, m); err != nil {
		panic(err)
	}
	raw := b.Bytes()
	// The IHDR chunk's width and height (ISO/IEC 15948 section 11.2.2) at bytes 16 to 23, and its CRC over the
	// chunk type and data at bytes 29 to 32 (section 5.3).
	for i, v := range []byte{0, 0, 0xEA, 0x60, 0, 0, 0xEA, 0x60} {
		raw[16+i] = v
	}
	binary.BigEndian.PutUint32(raw[29:33], crc32.ChecksumIEEE(raw[12:29]))
	return base64.StdEncoding.EncodeToString(raw)
}

func detectCases() []any {
	var cs []any
	find := func(note string, s shot, params obj, tol float64) {
		cs = append(cs, item(note, jpegB64(s.img, 90), params, valid("jpeg", obj{
			"page": 1, "valid": true, "problems": []any{}, "width": s.img.Rect.Dx(), "height": s.img.Rect.Dy(),
			"found": obj{"found": true, "corners": corners(s.corners, tol), "confidence": within(0.5, 1)},
		})))
	}
	s := photographed(photoPage(), photoLook, pinhole(15, 5, 3), flat(rgb{60, 58, 62}))
	noise(s.img, 3, 31)
	find("a page on a dark desk", s, nil, 5)
	s2 := photographed(photoPage(), photoLook, pinhole(35, -15, -8), wood(32))
	noise(s2.img, 3, 32)
	find("strong perspective on wood", s2, nil, 6)
	s3 := photographed(photoPage(), photoLook, pinhole(10, 8, 22), flat(rgb{170, 168, 160}))
	noise(s3.img, 2, 33)
	find("low contrast: a light page on a light gray desk, turned 22°", s3, nil, 6)
	s4 := photographed(photoPage(), photoLook, pinhole(18, -6, -4), flat(rgb{70, 80, 95}))
	finger(s4.img, s4.corners[2].X+60, s4.corners[2].Y+70, s4.corners[2].X-12, s4.corners[2].Y-10, 18)
	noise(s4.img, 3, 34)
	find("a finger over the bottom right corner", s4, nil, 8)
	cut := pinhole(12, 4, 20)
	cut.dx, cut.dy = 60, 60
	s5 := photographed(photoPage(), photoLook, cut, flat(rgb{55, 55, 60}))
	noise(s5.img, 3, 35)
	find("the frame cuts off the top right corner", s5, nil, 8)

	sc := scanOf(textPage(420, 560, "latin", 11, 32, false), scanLook)
	cs = append(cs, item("a flatbed scan: the page fills the image", jpegB64(sc, 90), nil, valid("jpeg", obj{
		"page": 1, "valid": true, "problems": []any{}, "width": 420, "height": 560,
		"found": obj{"found": false, "confidence": 0, "reason": "no_boundary"},
	})))
	empty := image.NewRGBA(image.Rect(0, 0, 480, 640))
	for i := range empty.Pix {
		empty.Pix[i] = 128
	}
	noise(empty, 4, 36)
	cs = append(cs, item("noise without any page", jpegB64(empty, 90), nil, valid("jpeg", obj{
		"page": 1, "valid": true, "problems": []any{}, "width": 480, "height": 640,
		"found": obj{"found": false, "confidence": 0, "reason": "no_boundary"},
	})))
	cs = append(cs, item("min_confidence 1 is more than any photo gives", jpegB64(s.img, 90), obj{"min_confidence": 1}, valid("jpeg", obj{
		"page": 1, "valid": true, "problems": []any{}, "width": 480, "height": 640,
		"found": obj{"found": false, "confidence": within(0.5, 0.999), "reason": "low_confidence"},
	})))
	w, h := s.rectSize()
	cs = append(cs, item("crop: the page found, rectified", jpegB64(s.img, 90), obj{"crop": true}, valid("jpeg", obj{
		"page": 1, "valid": true, "problems": []any{}, "width": 480, "height": 640,
		"found": obj{"found": true, "corners": corners(s.corners, 5), "confidence": within(0.5, 1)},
		"image": withRef(imageCheck("png", near(w, 0.03*w), near(h, 5)), flatTruth(s.pg, photoLook, int(w), int(h)), "psnr", 18),
	})))
	var turnedCorners [4]Point
	// After a quarter turn clockwise a point (x, y) of the 480 by 640 photo is at (640 − y, x); the corners keep
	// the page's own order.
	for i, p := range s.corners {
		turnedCorners[(i+1)%4] = Point{640 - p.Y, p.X}
	}
	cs = append(cs, item("rotate: a quarter turn first", jpegB64(s.img, 90), obj{"rotate": 90}, valid("jpeg", obj{
		"page": 1, "valid": true, "problems": []any{}, "width": 640, "height": 480,
		"found": obj{"found": true, "corners": corners(turnedCorners, 5), "confidence": within(0.5, 1)},
	})))
	return cs
}

func qualityCases() []any {
	var cs []any
	assess := func(note string, img string, input string, params obj, scores obj, reasons []any) {
		cs = append(cs, item(note, img, params, valid(input, pageResult(obj{
			"acceptable": len(reasons) == 0, "reasons": reasons, "scores": scores, "sharpness": within(0, 1e9),
			"found": obj{"check": "any"},
		}))))
	}
	low := func(v float64) obj { return within(0, v) }
	pg := textPage(420, 560, "latin", 11, 32, false)
	sharp := gray(scanOf(pg, scanLook))
	note := "a sharp scan is acceptable"
	assess(note, pngB64(sharp), "png", nil,
		obj{"blur": near(blurRef(note), 0.002), "glare": low(0.001), "occlusion": low(0.001), "incomplete": low(0.02)}, []any{})
	for _, sigma := range []float64{0.7, 1.5, 3} {
		b := gray(gaussBlur(scanOf(pg, scanLook), sigma))
		note := "a scan blurred by a Gaussian of σ " + fmtF(sigma) + " pixels"
		reasons := []any{"blur"}
		if sigma < 1 {
			reasons = []any{}
		}
		assess(note, pngB64(b), "png", nil,
			obj{"blur": near(blurRef(note), 0.002), "glare": low(0.001), "occlusion": low(0.001), "incomplete": low(0.02)}, reasons)
	}
	b := gray(gaussBlur(scanOf(pg, scanLook), 3))
	note = "blur: a threshold of 0.99 accepts the blurred scan"
	assess(note, pngB64(b), "png", obj{"thresholds": obj{"blur": 0.99}},
		obj{"blur": near(blurRef(note), 0.002), "glare": low(0.001), "occlusion": low(0.001), "incomplete": low(0.02)}, []any{})

	s := photographed(photoPage(), photoLook, pinhole(15, 5, 3), flat(rgb{60, 58, 62}))
	noise(s.img, 3, 41)
	assess("a clean photo is acceptable", jpegB64(s.img, 90), "jpeg", nil,
		obj{"blur": low(0.35), "glare": low(0.01), "occlusion": low(0.01), "incomplete": low(0.02)}, []any{})

	gl := photographed(photoPage(), photoLook, pinhole(15, 5, 3), flat(rgb{60, 58, 62}))
	c := gl.corners
	cx, cy := (c[0].X+c[2].X)/2+20, (c[0].Y+c[2].Y)/2-30
	glare(gl.img, cx, cy, 30, 24, 160)
	noise(gl.img, 2, 42)
	assess("glare: a highlight over the middle of a photo", jpegB64(gl.img, 90), "jpeg", nil,
		obj{"blur": low(0.35), "glare": within(0.01, 0.2), "occlusion": low(0.01), "incomplete": low(0.02)}, []any{"glare"})

	fg := photographed(photoPage(), photoLook, pinhole(15, 5, 3), flat(rgb{60, 58, 62}))
	c = fg.corners
	ry := (c[1].Y + c[2].Y) / 2
	finger(fg.img, 490, ry+30, (c[1].X+c[2].X)/2-55, ry, 22)
	noise(fg.img, 2, 43)
	assess("occlusion: a finger over the right edge of the page", jpegB64(fg.img, 90), "jpeg", nil,
		obj{"blur": low(0.35), "glare": low(0.01), "occlusion": within(0.01, 0.3), "incomplete": low(0.02)}, []any{"occlusion"})

	cut := pinhole(12, 4, 20)
	cut.dx, cut.dy = 60, 60
	ct := photographed(photoPage(), photoLook, cut, flat(rgb{55, 55, 60}))
	noise(ct.img, 2, 44)
	out := outsideShare(ct.corners, 480, 640)
	assess("incomplete: the frame cuts off a corner of the page", jpegB64(ct.img, 90), "jpeg", nil,
		obj{"blur": low(0.35), "glare": low(0.01), "occlusion": low(0.05), "incomplete": near(out, 0.03)}, []any{"incomplete"})

	shifted := &page{w: 420, h: 560}
	for _, p := range textPage(520, 560, "latin", 11, 32, false).ink {
		shifted.ink = append(shifted.ink, p)
	}
	assess("incomplete: a scan whose lines run off its right side", pngB64(gray(scanOf(shifted, scanLook))), "png", nil,
		obj{"blur": low(0.35), "glare": low(0.001), "occlusion": low(0.01), "incomplete": within(0.3, 0.9)}, []any{"incomplete"})
	return cs
}

func fmtF(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// outsideShare is the share of the perimeter of q outside the w by h image, measured on 4000 points per side.
func outsideShare(q [4]Point, w, h float64) float64 {
	var out, all float64
	for k := range 4 {
		a, b := q[k], q[(k+1)%4]
		l := math.Hypot(b.X-a.X, b.Y-a.Y)
		n := 4000
		o := 0
		for i := range n {
			t := (float64(i) + 0.5) / float64(n)
			x, y := a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t
			if x < 0 || y < 0 || x > w || y > h {
				o++
			}
		}
		out += l * float64(o) / float64(n)
		all += l
	}
	return out / all
}


// oracleF is the F-measure an oracle reaches on the input: each pixel is ink when its luma is nearer to the ink's
// than to the paper's under the light at its place, which the generator knows.
func oracleF(b64 string, lk look, mask *image.Gray) float64 {
	b, _ := base64.StdEncoding.DecodeString(b64)
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	lum := func(c rgb) float64 { return 0.299*c[0] + 0.587*c[1] + 0.114*c[2] }
	ink := image.NewGray(m.Bounds())
	bd := m.Bounds()
	for y := range bd.Dy() {
		for x := range bd.Dx() {
			r, g, bl, _ := m.At(x, y).RGBA()
			v := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 257
			if v > lk.light(Point{float64(x) + 0.5, float64(y) + 0.5})*(lum(lk.paper)+lum(lk.ink))/2 {
				ink.Pix[y*ink.Stride+x] = 255
			}
		}
	}
	return fmeasure(ink, mask)
}

// oracleMin expects a method without a reference implementation to come within margin of the oracle.
func oracleMin(b64 string, lk look, mask *image.Gray, margin float64) float64 {
	return round(oracleF(b64, lk, mask)-margin, 3)
}

func fmeasure(got, mask *image.Gray) float64 {
	var tp, fp, fn float64
	for i, v := range got.Pix {
		g, w := v < 128, mask.Pix[i] < 128
		switch {
		case g && w:
			tp++
		case g:
			fp++
		case w:
			fn++
		}
	}
	p, r := tp/(tp+fp), tp/(tp+fn)
	return 2 * p * r / (p + r)
}

// refMin expects a binarisation to reach the F-measure of the worst reference in tests/sources on the case, less
// 0.01.
func refMin(note string, mask *image.Gray) float64 {
	worst := 1.0
	n := 0
	for _, name := range []string{"doxa", "OpenCV", "scikit-image"} {
		for _, e := range sources(name).Entries {
			if e.Case == note && e.Image != "" {
				worst = math.Min(worst, fmeasure(decodePNG(e.Image), mask))
				n++
			}
		}
	}
	if n == 0 {
		panic("no reference output for " + note)
	}
	return round(worst-0.01, 3)
}

type sourceFile struct {
	Entries []struct {
		Case       string  `json:"case"`
		Image      string  `json:"image"`
		BlurEffect float64 `json:"blur_effect"`
	} `json:"entries"`
}

// sources reads tests/sources/<name>.json, which bench/native/scan_parts.py export writes from the inputs here.
func sources(name string) sourceFile {
	b, err := os.ReadFile(filepath.Join("tests", "sources", strings.ToLower(name)+".json"))
	if err != nil {
		panic(err)
	}
	var f sourceFile
	if err := json.Unmarshal(b, &f); err != nil {
		panic(err)
	}
	return f
}

func reference(name, note string) *image.Gray {
	for _, e := range sources(name).Entries {
		if e.Case == note && e.Image != "" {
			return decodePNG(e.Image)
		}
	}
	panic("no " + name + " output for " + note)
}

func blurRef(note string) float64 {
	for _, e := range sources("scikit-image").Entries {
		if e.Case == note && e.Image == "" {
			return e.BlurEffect
		}
	}
	panic("no blur_effect for " + note)
}

func decodePNG(b64 string) *image.Gray {
	b, _ := base64.StdEncoding.DecodeString(b64)
	m, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	g := image.NewGray(m.Bounds())
	for y := range m.Bounds().Dy() {
		for x := range m.Bounds().Dx() {
			r, gg, bl, _ := m.At(x, y).RGBA()
			g.Pix[y*g.Stride+x] = clamp((0.299*float64(r) + 0.587*float64(gg) + 0.114*float64(bl)) / 257)
		}
	}
	return g
}

// decodedGray is the gray image a JPEG in base64 decodes to, as the case's input is read.
func decodedGray(b64 string) *image.Gray {
	b, _ := base64.StdEncoding.DecodeString(b64)
	m, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	g, ok := m.(*image.Gray)
	if !ok {
		panic("not a gray JPEG")
	}
	return g
}
