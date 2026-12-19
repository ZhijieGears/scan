// Command make writes the cases of tests/cases from synthetic document images with known ground truth: pages
// rendered from the outlines of their glyphs (Go Regular and Noto subsets, render.go), turned by a known angle,
// photographed through a known pinhole camera, blurred by a known Gaussian, lit unevenly, with glare and fingers
// of known extent. Expected values are that ground truth, with the tolerances each check allows; nothing here
// runs the implementation under test (launchpad gears/README.md section 2.4).
//
//	go run ./tests/make <dir>
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

type obj = map[string]any

func near(v, within float64) obj { return obj{"near": round(v, 3), "within": within} }

func within(lo, hi float64) obj { return obj{"min": lo, "max": hi} }

func round(v float64, d int) float64 {
	p := math.Pow(10, float64(d))
	return math.Round(v*p) / p
}

func pngB64(m image.Image) string {
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, m); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func jpegB64(m image.Image, q int) string {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: q}); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// imageCheck is the spec scancheck compares a result image with: its format and size, and, with ref, a metric
// against the reference image.
func imageCheck(format string, w, h obj) obj { return obj{"check": "image", "format": format, "width": w, "height": h} }

// withRef adds the reference as a gray PNG: the metrics compare luma.
func withRef(c obj, ref image.Image, metric string, min float64) obj {
	c["ref"] = pngB64(lumaOf(ref))
	c["metric"] = metric
	c["min"] = min
	return c
}

func exactly(v int) obj { return obj{"min": v, "max": v} }

func corners(q [4]Point, tol float64) []any {
	out := make([]any, 4)
	for i, p := range q {
		out[i] = obj{"x": near(p.X, tol), "y": near(p.Y, tol)}
	}
	return out
}

func write(dir, name string, v any) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		panic(err)
	}
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil { //nolint:gosec // generated test data
		panic(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tests/make <dir>")
		os.Exit(2)
	}
	dir := os.Args[1]
	write(dir, "cases/process.json", obj{"operation": "process", "cases": processCases()})
	write(dir, "cases/detectPage.json", obj{"operation": "detectPage", "cases": detectCases()})
	write(dir, "cases/assessQuality.json", obj{"operation": "assessQuality", "cases": qualityCases()})
}

func lumaOf(m image.Image) *image.Gray {
	if g, ok := m.(*image.Gray); ok {
		return g
	}
	b := m.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := range b.Dy() {
		for x := range b.Dx() {
			r, gg, bl, _ := m.At(b.Min.X+x, b.Min.Y+y).RGBA()
			g.Pix[y*g.Stride+x] = clamp((0.299*float64(r) + 0.587*float64(gg) + 0.114*float64(bl)) / 257)
		}
	}
	return g
}
