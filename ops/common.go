// Package ops implements the scan Gear's operations on the pages the image Gear decodes
// (github.com/ZhijieGears/image v0.2.0 ops: the formats, the limits checked before decoding, the EXIF
// orientation and the encoders).
package ops

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"

	imggen "github.com/ZhijieGears/image/gen"
	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/gen"
)

// DefaultLimits are the image Gear's, but for pixels: 50000000 keeps a 48-megapixel photo and about 600 MB per page
// (contract/openapi.yaml, info).
func DefaultLimits() imgops.Limits {
	l := imgops.DefaultLimits()
	l.Pixels = 50000000
	return l
}

type RequestError = imgops.RequestError

type pageFunc func(i int, m *image.RGBA) error

// source reads one input and calls each for every page asked for, decoded, oriented by its EXIF orientation,
// laid on white and turned by rotate degrees clockwise. It returns the problems of the whole input; a page asked
// for that the file does not have is reported to missing.
func source(ctx context.Context, b64 string, l imgops.Limits, pages []int, rotate int, each pageFunc, missing func(i int, p gen.ValueProblem)) (gen.OptInputFormat, []gen.ValueProblem, error) {
	s, p := imgops.Load(ctx, b64, imgops.Env{Limits: l})
	if err := ctx.Err(); err != nil {
		return gen.OptInputFormat{}, nil, err
	}
	if p != nil {
		return gen.OptInputFormat{}, []gen.ValueProblem{gen.ValueProblem(p.Value)}, nil
	}
	in := gen.NewOptInputFormat(gen.InputFormat(s.Format))
	list := pages
	if len(list) == 0 {
		for i := range s.Pages {
			list = append(list, i+1)
		}
	}
	for _, n := range list {
		if n > s.Pages {
			missing(n, gen.ValueProblem(imgops.ProblemPage))
			continue
		}
		m, p := s.Oriented(n-1, true)
		if err := ctx.Err(); err != nil {
			return in, nil, err
		}
		if p != nil {
			missing(n, gen.ValueProblem(p.Value))
			continue
		}
		if !imgops.Opaque(m) {
			imgops.Flatten(m, white)
		}
		m = cv.QuarterTurn(m, rotate/90)
		if err := each(n, m); err != nil {
			return in, nil, err
		}
		if err := ctx.Err(); err != nil {
			return in, nil, err
		}
	}
	return in, []gen.ValueProblem{}, nil
}

var white = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}

// sizeProblem is the image Gear's check of an output's size against the limits.
func sizeProblem(l imgops.Limits, w, h int) []gen.ValueProblem {
	if p := l.Size(w, h); p != nil {
		return []gen.ValueProblem{gen.ValueProblem(p.Value)}
	}
	return nil
}

type output struct {
	format   imggen.OutputFormat
	quality  int
	lossless bool
}

func outputOf(o gen.OptOutput) output {
	out := output{format: imggen.OutputFormatPNG}
	if v, ok := o.Get(); ok {
		if f, ok := v.Format.Get(); ok {
			out.format = imggen.OutputFormat(f)
		}
		out.quality = v.Quality.Or(0)
		out.lossless = v.Lossless.Or(false)
	}
	return out
}

// encode writes m in the output format, keeping the source's ICC profile where the format holds one.
func encode(m *image.RGBA, o output) (gen.OutImage, []gen.ValueProblem, error) {
	b, p, err := imgops.Encode([]*image.RGBA{m}, imgops.Out{Format: o.format, Quality: o.quality, Lossless: o.lossless, Background: white})
	if err != nil {
		return gen.OutImage{}, nil, fmt.Errorf("encode %s: %w", o.format, err)
	}
	if p != nil {
		return gen.OutImage{}, []gen.ValueProblem{gen.ValueProblem(p.Value)}, nil
	}
	oi := imgops.OutImage(b, o.format, []*image.RGBA{m})
	return gen.OutImage{Data: oi.Data, Format: gen.OutputFormat(oi.Format), Width: oi.Width, Height: oi.Height, Bytes: oi.Bytes}, nil, nil
}

func round(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func quadOf(q gen.Quad) cv.Quad {
	var out cv.Quad
	for i := range 4 {
		out[i] = cv.Point{X: q[i].X, Y: q[i].Y}
	}
	return out
}

func genQuad(q cv.Quad) gen.Quad {
	out := make(gen.Quad, 4)
	for i, p := range q {
		out[i] = gen.Point{X: round(p.X, 2), Y: round(p.Y, 2)}
	}
	return out
}

func found(p cv.Page) gen.Found {
	f := gen.Found{Found: p.Found, Confidence: round(p.Confidence, 3)}
	if p.Found {
		f.Corners = genQuad(p.Corners)
	} else {
		f.Reason = gen.NewOptPageReason(gen.PageReason(p.Reason))
	}
	return f
}

// Page reasons, quality reasons and value problems are x-extensible-enum, for which ogen v1.27.0 generates no
// constants.
const (
	ReasonBlur       gen.QualityReason = "blur"
	ReasonGlare      gen.QualityReason = "glare"
	ReasonOcclusion  gen.QualityReason = "occlusion"
	ReasonIncomplete gen.QualityReason = "incomplete"
)

func QualityReasons() []gen.QualityReason {
	return []gen.QualityReason{ReasonBlur, ReasonGlare, ReasonOcclusion, ReasonIncomplete}
}

func PageReasons() []gen.PageReason {
	return []gen.PageReason{cv.ReasonNoBoundary, cv.ReasonLowConfidence}
}

func ValueProblems() []gen.ValueProblem {
	return []gen.ValueProblem{
		gen.ValueProblem(imgops.ProblemFormat), gen.ValueProblem(imgops.ProblemCorrupt), gen.ValueProblem(imgops.ProblemUnsupported),
		gen.ValueProblem(imgops.ProblemBytes), gen.ValueProblem(imgops.ProblemPixels), gen.ValueProblem(imgops.ProblemPages),
		gen.ValueProblem(imgops.ProblemPage), gen.ValueProblem(imgops.ProblemOutput),
	}
}
