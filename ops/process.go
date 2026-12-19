package ops

import (
	"context"
	"image"
	"math"

	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/gen"
)

// Defaults of the steps (contract/openapi.yaml, CropStep to BinarizeStep).
const (
	DefaultMinConfidence  = 0.5
	DefaultMaxAngle       = 45.0
	DefaultMinAngle       = 0.05
	DefaultSkewConfidence = 0.3
	DefaultMedianRadius   = 1
	DefaultLow            = 1.0
	DefaultHigh           = 99.0
	DefaultClip           = 2.0
	DefaultTiles          = 8
	DefaultSauvolaK       = 0.2
	DefaultWolfK          = 0.5
	// skewSide is the longer side the skew is measured at (contract/openapi.yaml, DeskewStep).
	skewSide = 1600
)

func Process(ctx context.Context, req *gen.ProcessRequest, b64 string, l imgops.Limits) (gen.ProcessResult, error) {
	res := gen.ProcessResult{Problems: []gen.ValueProblem{}, Pages: []gen.ProcessedPage{}}
	out := outputOf(req.Output)
	in, problems, err := source(ctx, b64, l, req.Pages, int(req.Rotate.Or(gen.Rotate0)), func(n int, m *image.RGBA) error {
		pg, err := processPage(ctx, req, m, l, out)
		pg.Page = n
		res.Pages = append(res.Pages, pg)
		return err
	}, func(n int, p gen.ValueProblem) {
		res.Pages = append(res.Pages, gen.ProcessedPage{Page: n, Problems: []gen.ValueProblem{p}})
	})
	if err != nil {
		return res, err
	}
	res.Input, res.Problems = in, problems
	res.Valid = len(problems) == 0 && len(res.Pages) > 0
	for _, p := range res.Pages {
		res.Valid = res.Valid && p.Valid
	}
	return res, nil
}

func invalid(p gen.ProcessedPage, problems []gen.ValueProblem) gen.ProcessedPage {
	p.Problems = problems
	p.Image = gen.OptOutImage{}
	return p
}

func processPage(ctx context.Context, req *gen.ProcessRequest, m *image.RGBA, l imgops.Limits, out output) (gen.ProcessedPage, error) {
	pg := gen.ProcessedPage{Problems: []gen.ValueProblem{}}
	if c, ok := req.Crop.Get(); ok {
		rep := gen.CropReport{}
		var q cv.Quad
		if len(c.Corners) == 4 {
			q = quadOf(c.Corners)
			rep.Found = gen.Found{Found: true, Corners: genQuad(q), Confidence: 1}
		} else {
			p, err := cv.FindPage(ctx, m, c.MinConfidence.Or(DefaultMinConfidence))
			if err != nil {
				return pg, err
			}
			rep.Found = found(p)
			q = p.Corners
		}
		if rep.Found.Found {
			w, h := cv.RectSize(q, m.Rect.Dx(), m.Rect.Dy())
			if cw, ok := c.Width.Get(); ok {
				if ch, ok := c.Height.Get(); ok {
					w, h = cw, ch
				}
			}
			if p := sizeProblem(l, w, h); p != nil {
				return invalid(pg, p), nil
			}
			r, err := cv.Rectify(ctx, m, q, w, h, cv.White)
			if err != nil {
				return pg, err
			}
			m = r
			rep.Applied = true
		}
		pg.Crop = gen.NewOptCropReport(rep)
	}
	if d, ok := req.Deskew.Get(); ok {
		r, rep, problems, err := deskew(ctx, m, d, l)
		if err != nil || problems != nil {
			return invalid(pg, problems), err
		}
		m = r
		pg.Deskew = gen.NewOptDeskewReport(rep)
	}
	var err error
	if s, ok := req.Shadow.Get(); ok {
		win := s.Window.Or(max(15, int(math.Round(0.04*float64(min(m.Rect.Dx(), m.Rect.Dy()))))))
		if m, err = cv.Background(ctx, m, m, win); err != nil {
			return pg, err
		}
	}
	if d, ok := req.Denoise.Get(); ok {
		if m, err = cv.Median(ctx, m, d.Radius.Or(DefaultMedianRadius)); err != nil {
			return pg, err
		}
	}
	if e, ok := req.Enhance.Get(); ok {
		if e.Method.Or(gen.EnhanceStepMethodStretch) == gen.EnhanceStepMethodClahe {
			m, err = cv.CLAHE(ctx, m, m, e.Tiles.Or(DefaultTiles), e.ClipLimit.Or(DefaultClip))
		} else {
			m, err = cv.Stretch(ctx, m, m, e.Low.Or(DefaultLow), e.High.Or(DefaultHigh))
		}
		if err != nil {
			return pg, err
		}
	}
	if b, ok := req.Binarize.Get(); ok {
		r, rep, err := binarize(ctx, m, b)
		if err != nil {
			return pg, err
		}
		m = r
		pg.Binarize = gen.NewOptBinarizeReport(rep)
	}
	img, problems, err := encode(m, out)
	if err != nil || problems != nil {
		return invalid(pg, problems), err
	}
	pg.Image = gen.NewOptOutImage(img)
	pg.Valid = true
	return pg, nil
}

func deskew(ctx context.Context, m *image.RGBA, d gen.DeskewStep, l imgops.Limits) (*image.RGBA, gen.DeskewReport, []gen.ValueProblem, error) {
	small, err := cv.ShrinkRGBA(ctx, m, cv.Factor(m.Rect.Dx(), m.Rect.Dy(), skewSide))
	if err != nil {
		return nil, gen.DeskewReport{}, nil, err
	}
	g, err := cv.GrayOf(ctx, small)
	if err != nil {
		return nil, gen.DeskewReport{}, nil, err
	}
	s, err := cv.FindSkew(ctx, g, d.MaxAngle.Or(DefaultMaxAngle))
	if err != nil {
		return nil, gen.DeskewReport{}, nil, err
	}
	rep := gen.DeskewReport{Angle: round(s.Angle, 2), Confidence: round(s.Confidence, 3), Lines: gen.DeskewReportLinesHorizontal}
	if s.Vertical {
		rep.Lines = gen.DeskewReportLinesVertical
	}
	if s.Confidence < d.MinConfidence.Or(DefaultSkewConfidence) || math.Abs(s.Angle) < d.MinAngle.Or(DefaultMinAngle) {
		return m, rep, nil, nil
	}
	w, h := float64(m.Rect.Dx()), float64(m.Rect.Dy())
	c, sn := math.Abs(math.Cos(s.Angle*math.Pi/180)), math.Abs(math.Sin(s.Angle*math.Pi/180))
	if p := sizeProblem(l, int(math.Ceil(w*c+h*sn)), int(math.Ceil(w*sn+h*c))); p != nil {
		return nil, rep, p, nil
	}
	r, err := cv.Rotate(ctx, m, -s.Angle, cv.Paper(small))
	if err != nil {
		return nil, rep, nil, err
	}
	rep.Applied = true
	return r, rep, nil, nil
}

func binarize(ctx context.Context, m *image.RGBA, b gen.BinarizeStep) (*image.RGBA, gen.BinarizeReport, error) {
	g, err := cv.GrayOf(ctx, m)
	if err != nil {
		return nil, gen.BinarizeReport{}, err
	}
	method := b.Method.Or(gen.BinarizeStepMethodSauvola)
	rep := gen.BinarizeReport{Method: gen.BinarizeReportMethod(method)}
	var out *cv.Gray
	switch method {
	case gen.BinarizeStepMethodOtsu:
		hist := g.Histogram()
		t := cv.Otsu(&hist)
		rep.Threshold = gen.NewOptInt(t)
		out = cv.Threshold(g, t)
	case gen.BinarizeStepMethodSauvola, gen.BinarizeStepMethodWolf:
		win := b.Window.Or(cv.Window(g.W, g.H, 2)) | 1
		k := b.K.Or(DefaultSauvolaK)
		if method == gen.BinarizeStepMethodWolf {
			k = b.K.Or(DefaultWolfK)
			out, err = cv.Wolf(ctx, g, win, k)
		} else {
			out, err = cv.Sauvola(ctx, g, win, k)
		}
		if err != nil {
			return nil, rep, err
		}
		rep.Window, rep.K = gen.NewOptInt(win), gen.NewOptFloat64(k)
	}
	cv.Fill(m, out)
	return m, rep, nil
}
