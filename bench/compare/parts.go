package compare

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/ZhijieGears/devkit/go/bench"

	"github.com/ZhijieGears/scan/bench/adapt/bild"
	"github.com/ZhijieGears/scan/bench/adapt/doxa"
	"github.com/ZhijieGears/scan/bench/adapt/gift"
	"github.com/ZhijieGears/scan/bench/adapt/leptonica"
	"github.com/ZhijieGears/scan/bench/adapt/malcolmston"
	"github.com/ZhijieGears/scan/bench/adapt/opencv"
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/cases"
	"github.com/ZhijieGears/scan/bench/kit"
	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/internal/casejson"
	"github.com/ZhijieGears/scan/scancheck"
)

const Own = "自己写"

type Candidate struct {
	Name      string
	Footprint string
	Prepare   func(c map[string]any) any
	Run       func(in any) any
}

func (c Candidate) Input(k map[string]any) any {
	if c.Prepare == nil {
		return k
	}
	return c.Prepare(k)
}

type Part struct {
	Name       string
	Input      []string
	Candidates []Candidate
	Check      func(got any, k map[string]any) bool
}

// Parts are the parts with candidates that run in Go; the others are in bench/native.yaml.
var Parts = []Part{
	{Name: "纠偏", Check: skewOK, Candidates: []Candidate{
		{Name: Own, Footprint: "own-deskew", Prepare: own.PrepareImage, Run: own.Deskew},
		{Name: "Leptonica@wasm", Footprint: "leptonica-deskew", Prepare: leptonica.PrepareDeskew, Run: leptonica.Deskew},
	}},
	{Name: "透视矫正", Check: imageOK(4), Candidates: []Candidate{
		{Name: Own, Footprint: "own-rectify", Prepare: own.PrepareWarp, Run: own.Rectify},
		{Name: "malcolmston/opencv", Footprint: "malcolmston-rectify", Prepare: own.PrepareWarp, Run: malcolmston.Rectify},
		{Name: "OpenCV@wasm", Footprint: "opencv-warp", Prepare: opencv.PrepareWarp, Run: opencv.Warp},
	}},
	{Name: "去噪", Check: imageOK(0), Candidates: []Candidate{
		{Name: Own, Footprint: "own-median", Prepare: own.PrepareImage, Run: own.Median},
		{Name: "gift", Footprint: "gift-median", Prepare: own.PrepareImage, Run: gift.Median},
		{Name: "bild", Footprint: "bild-median", Prepare: own.PrepareImage, Run: bild.Median},
		{Name: "malcolmston/opencv", Footprint: "malcolmston-median", Prepare: own.PrepareImage, Run: malcolmston.Median},
		{Name: "Leptonica@wasm", Footprint: "leptonica-median", Prepare: leptonica.PrepareMedian, Run: leptonica.Median},
		{Name: "OpenCV@wasm", Footprint: "opencv-median", Prepare: opencv.PrepareImage, Run: opencv.Median},
	}},
	{Name: "增强", Check: imageOK(4), Candidates: []Candidate{
		{Name: Own, Footprint: "own-enhance", Prepare: own.PrepareEnhance, Run: own.Enhance},
		{Name: "OpenCV@wasm", Footprint: "opencv-enhance", Prepare: opencv.PrepareEnhance, Run: opencv.Enhance},
	}},
	{Name: "二值化", Check: binOK, Candidates: []Candidate{
		{Name: Own, Footprint: "own-binarize", Prepare: own.PrepareBin, Run: own.Binarize},
		{Name: "doxa@wasm", Footprint: "doxa-binarize", Prepare: doxa.Prepare, Run: doxa.Binarize},
	}},
	{Name: "去阴影", Check: imageOK(4), Candidates: []Candidate{
		{Name: Own, Footprint: "own-shadow", Prepare: own.PrepareImage, Run: own.Background},
		{Name: "Leptonica@wasm", Footprint: "leptonica-shadow", Prepare: leptonica.PrepareShadow, Run: leptonica.Shadow},
		{Name: "OpenCV@wasm", Footprint: "opencv-shadow", Prepare: opencv.PrepareImage, Run: opencv.Shadow},
	}},
	{Name: "页面边缘检测", Check: pageOK, Candidates: []Candidate{
		{Name: Own, Footprint: "own-page", Prepare: own.PrepareImage, Run: own.FindPage},
	}},
	{Name: "模糊判定", Check: blurOK, Candidates: []Candidate{
		{Name: Own, Footprint: "own-blur", Prepare: own.PrepareBlur, Run: own.Blur},
	}},
}

func skewOK(got any, c map[string]any) bool {
	s, ok := got.(kit.Skew)
	want := kit.Sub(kit.Want(c), "deskew")
	if !ok || want == nil {
		return false
	}
	if s.Lines == "" {
		spec, ok := want["angle"].(map[string]any)
		if !ok {
			// A page without ink: no angle, or the one expected (contract/openapi.yaml, DeskewReport).
			v, _ := scancheck.Num(want["angle"])
			return math.IsNaN(s.Angle) || s.Angle == v
		}
		n, _ := scancheck.Num(spec["near"])
		d := math.Mod(s.Angle-n+45+3600, 90) - 45
		w, _ := scancheck.Num(spec["within"])
		return math.Abs(d) <= w+1e-9
	}
	return kit.Near(s.Angle, want["angle"], 1) && s.Lines == want["lines"]
}

func imageOK(loose float64) func(got any, c map[string]any) bool {
	return func(got any, c map[string]any) bool {
		m, ok := got.(image.Image)
		return ok && kit.ImageOK(m, c, loose)
	}
}

func binOK(got any, c map[string]any) bool {
	g, ok := got.(*cv.Gray)
	return ok && kit.ImageOK(cv.RGBAOf(g), c, 0.05)
}

func pageOK(got any, c map[string]any) bool {
	p, ok := got.(kit.Page)
	found := kit.Sub(kit.Want(c), "found")
	if !ok || found == nil || p.Found != (found["found"] == true) {
		return false
	}
	pts, _ := found["corners"].([]any)
	for i, w := range pts {
		wm, _ := w.(map[string]any)
		if !kit.Near(p.Corners[i].X, wm["x"], kit.Factor(c)) || !kit.Near(p.Corners[i].Y, wm["y"], kit.Factor(c)) {
			return false
		}
	}
	return true
}

func blurOK(got any, c map[string]any) bool {
	v, ok := got.(float64)
	if !ok {
		return false
	}
	if kit.Factor(c) != 1 {
		return v >= 0 && v <= 1
	}
	return len(scancheck.Match("blur", v, kit.Sub(kit.Want(c), "scores")["blur"])) == 0
}

func Find(names []string) ([]Part, error) {
	if len(names) == 0 {
		return Parts, nil
	}
	var out []Part
	for _, n := range names {
		i := slices.IndexFunc(Parts, func(p Part) bool { return p.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("no part named %q", n)
		}
		out = append(out, Parts[i])
	}
	return out, nil
}

func (p Part) Cases(root string) ([]map[string]any, []string, error) {
	src, err := cases.Of(p.Name)
	if err != nil {
		return nil, nil, err
	}
	return src.Read(p.Name, root)
}

func (p Part) BenchCandidates(cs []map[string]any) []bench.Candidate {
	var out []bench.Candidate
	for i, c := range p.Candidates {
		if c.Footprint == "" {
			continue
		}
		b := bench.Candidate{Index: i, Calls: make([]func(), len(cs))}
		for j, k := range cs {
			in := c.Input(k)
			b.Calls[j] = func() { c.Run(in) }
		}
		out = append(out, b)
	}
	return out
}

func (p Part) Passes(c Candidate, in any, k map[string]any, echo []string) (pass bool) {
	defer func() {
		if recover() != nil {
			pass = false
		}
	}()
	if p.Check != nil {
		return p.Check(c.Run(in), k)
	}
	return casejson.Matches(c.Run(in), k, p.Input, echo)
}
