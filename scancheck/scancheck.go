// Package scancheck compares results with the expectations of tests/cases, for the tests and for bench: numbers
// near a value or within a range, and result images against reference images by an exact match, PSNR or the
// F-measure of their ink.
package scancheck

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"slices"

	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/internal/casejson"
)

func Num(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// Match lists how got differs from want, at path. In want, {near, within} accepts a number at most within from
// near, {min, max} (either may be left out) a number between them, {check: any} anything present, {check: image}
// an image (Image); other objects and arrays are compared member by member, the rest exactly.
func Match(path string, got, want any) []string {
	switch w := want.(type) {
	case map[string]any:
		if n, ok := w["near"]; ok {
			return number(path, got, func(v float64) bool {
				c, _ := Num(n)
				d, _ := Num(w["within"])
				return math.Abs(v-c) <= d+1e-9
			}, w)
		}
		if c, _ := w["check"].(string); c == "any" {
			if got == nil {
				return []string{path + ": missing"}
			}
			return nil
		} else if c == "image" {
			return Image(path, got, w)
		}
		_, hasMin := w["min"]
		_, hasMax := w["max"]
		if (hasMin || hasMax) && len(w) <= 2 {
			return number(path, got, func(v float64) bool {
				lo, okLo := Num(w["min"])
				hi, okHi := Num(w["max"])
				return (!okLo || v >= lo-1e-9) && (!okHi || v <= hi+1e-9)
			}, w)
		}
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: %v, want an object", path, got)}
		}
		var out []string
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		slices.Sort(sorted)
		for _, k := range sorted {
			wv, inW := w[k]
			gv, inG := g[k]
			switch {
			case !inW:
				out = append(out, fmt.Sprintf("%s.%s: %v not expected", path, k, short(gv)))
			case !inG:
				out = append(out, fmt.Sprintf("%s.%s: missing, want %v", path, k, short(wv)))
			default:
				out = append(out, Match(path+"."+k, gv, wv)...)
			}
		}
		return out
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s: %v, want %d items", path, short(got), len(w))}
		}
		var out []string
		for i := range w {
			out = append(out, Match(fmt.Sprintf("%s[%d]", path, i), g[i], w[i])...)
		}
		return out
	}
	if !casejson.Same(got, want) {
		return []string{fmt.Sprintf("%s: %v, want %v", path, short(got), want)}
	}
	return nil
}

func short(v any) string {
	s := fmt.Sprint(v)
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

func number(path string, got any, ok func(float64) bool, want map[string]any) []string {
	v, isNum := Num(got)
	if !isNum || !ok(v) {
		return []string{fmt.Sprintf("%s: %v, want %v", path, short(got), want)}
	}
	return nil
}

// Decode reads an image file as the Gear reads its inputs, oriented, as RGBA.
func Decode(b []byte) (*image.RGBA, error) {
	s, p := imgops.Open(context.Background(), b, imgops.Env{Limits: imgops.DefaultLimits()})
	if p != nil {
		return nil, p
	}
	m, p := s.Oriented(0, true)
	if p != nil {
		return nil, p
	}
	return m, nil
}

// Image checks a result image: format, width and height as Match does, bytes against the data, and with ref the
// metric (exact, psnr or fmeasure) against the reference PNG at least min.
func Image(path string, got any, want map[string]any) []string {
	g, ok := got.(map[string]any)
	if !ok {
		return []string{path + ": no image"}
	}
	var out []string
	for _, k := range []string{"format", "width", "height"} {
		if w, ok := want[k]; ok {
			out = append(out, Match(path+"."+k, g[k], w)...)
		}
	}
	data, err := base64.StdEncoding.DecodeString(fmt.Sprint(g["data"]))
	if err != nil {
		return append(out, path+".data: not base64")
	}
	if n, _ := Num(g["bytes"]); int(n) != len(data) {
		out = append(out, fmt.Sprintf("%s.bytes: %v, the data has %d", path, g["bytes"], len(data)))
	}
	ref, ok := want["ref"].(string)
	if !ok || len(out) > 0 {
		return out
	}
	m, err := Decode(data)
	if err != nil {
		return append(out, path+": the image cannot be read: "+err.Error())
	}
	rb, _ := base64.StdEncoding.DecodeString(ref)
	r, err := png.Decode(bytes.NewReader(rb))
	if err != nil {
		return append(out, path+".ref: "+err.Error())
	}
	min, _ := Num(want["min"])
	v, err := Metric(fmt.Sprint(want["metric"]), m, r)
	if err != nil {
		return append(out, path+": "+err.Error())
	}
	if v < min {
		out = append(out, fmt.Sprintf("%s: %s %.4g, want at least %v", path, want["metric"], v, min))
	}
	return out
}

func lumaPlane(m image.Image, w, h int) []float64 {
	b := m.Bounds()
	out := make([]float64, w*h)
	for y := range h {
		for x := range w {
			// Nearest neighbour when the sizes differ.
			sx := b.Min.X + x*b.Dx()/w
			sy := b.Min.Y + y*b.Dy()/h
			r, g, bl, _ := m.At(sx, sy).RGBA()
			out[y*w+x] = (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 257
		}
	}
	return out
}

// Metric compares m with ref on the luma (ITU-R BT.601) at ref's size (m read at the nearest pixel when its size
// differs): exact is 1 when every level is equal and 0 otherwise, psnr is 10 log10(255² / MSE) in dB (99 when
// equal), fmeasure is 2 P R / (P + R) of the ink (luma below 128) of m against that of ref, as the DIBCO contests
// score binarisation (Pratikakis, Gatos and Ntirogiannis, ICDAR 2013 document image binarization contest (2013)).
func Metric(metric string, m image.Image, ref image.Image) (float64, error) {
	rb := ref.Bounds()
	w, h := rb.Dx(), rb.Dy()
	mb := m.Bounds()
	if metric == "exact" && (mb.Dx() != w || mb.Dy() != h) {
		return 0, fmt.Errorf("size %dx%d, ref %dx%d", mb.Dx(), mb.Dy(), w, h)
	}
	a, b := lumaPlane(m, w, h), lumaPlane(ref, w, h)
	switch metric {
	case "exact":
		for i := range a {
			if math.Round(a[i]) != math.Round(b[i]) {
				return 0, nil
			}
		}
		return 1, nil
	case "psnr":
		mse := 0.0
		for i := range a {
			d := a[i] - b[i]
			mse += d * d
		}
		mse /= float64(len(a))
		if mse == 0 {
			return 99, nil
		}
		return 10 * math.Log10(255*255/mse), nil
	case "fmeasure":
		var tp, fp, fn float64
		for i := range a {
			gi, ri := a[i] < 128, b[i] < 128
			switch {
			case gi && ri:
				tp++
			case gi:
				fp++
			case ri:
				fn++
			}
		}
		if tp == 0 {
			return 0, nil
		}
		p, r := tp/(tp+fp), tp/(tp+fn)
		return 2 * p * r / (p + r), nil
	}
	return 0, fmt.Errorf("unknown metric %q", metric)
}
