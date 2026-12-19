package ops

import (
	"context"
	"image"
	"math"

	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/gen"
)

// Default thresholds and the scales the checks look at (contract/openapi.yaml, AssessQualityRequest).
const (
	DefaultBlur       = 0.35
	DefaultGlare      = 0.01
	DefaultOcclusion  = 0.01
	DefaultIncomplete = 0.02
	blurSide          = 2000
	glareSide         = 1000
	occlusionSide     = 600
)

func AssessQuality(ctx context.Context, req *gen.AssessQualityRequest, b64 string, l imgops.Limits) (gen.QualityResult, error) {
	res := gen.QualityResult{Problems: []gen.ValueProblem{}, Pages: []gen.AssessedPage{}}
	th := req.Thresholds.Or(gen.Thresholds{})
	limits := [4]float64{th.Blur.Or(DefaultBlur), th.Glare.Or(DefaultGlare), th.Occlusion.Or(DefaultOcclusion), th.Incomplete.Or(DefaultIncomplete)}
	minConf := req.MinConfidence.Or(DefaultMinConfidence)
	in, problems, err := source(ctx, b64, l, req.Pages, int(req.Rotate.Or(gen.Rotate0)), func(n int, m *image.RGBA) error {
		pg, err := assess(ctx, m, minConf, limits)
		pg.Page = n
		res.Pages = append(res.Pages, pg)
		return err
	}, func(n int, p gen.ValueProblem) {
		res.Pages = append(res.Pages, gen.AssessedPage{Page: n, Problems: []gen.ValueProblem{p}})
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

// pageRegion is the page of m at most side pixels on its longer side: the page found, rectified, or all of m.
func pageRegion(ctx context.Context, m *image.RGBA, p cv.Page, side int) (*image.RGBA, error) {
	if !p.Found {
		return cv.ShrinkRGBA(ctx, m, cv.Factor(m.Rect.Dx(), m.Rect.Dy(), side))
	}
	w, h := cv.RectSize(p.Corners, m.Rect.Dx(), m.Rect.Dy())
	f := cv.Factor(w, h, side)
	small, err := cv.ShrinkRGBA(ctx, m, f)
	if err != nil {
		return nil, err
	}
	q := p.Corners
	for i := range q {
		q[i] = cv.Point{X: q[i].X / float64(f), Y: q[i].Y / float64(f)}
	}
	// What lies outside the image is filled with the paper's colour, so it counts as neither glare nor occlusion.
	return cv.Rectify(ctx, small, q, max(1, (w+f-1)/f), max(1, (h+f-1)/f), cv.Paper(small))
}

func assess(ctx context.Context, m *image.RGBA, minConf float64, limits [4]float64) (gen.AssessedPage, error) {
	pg := gen.AssessedPage{Problems: []gen.ValueProblem{}, Valid: true}
	p, err := cv.FindPage(ctx, m, minConf)
	if err != nil {
		return pg, err
	}
	pg.Found = gen.NewOptFound(found(p))
	region, err := pageRegion(ctx, m, p, blurSide)
	if err != nil {
		return pg, err
	}
	g, err := cv.GrayOf(ctx, region)
	if err != nil {
		return pg, err
	}
	var scores [4]float64
	scores[0] = cv.BlurEffect(g)
	pg.Sharpness = gen.NewOptFloat64(round(cv.LaplacianVariance(g), 2))
	if err := ctx.Err(); err != nil {
		return pg, err
	}
	glare, err := cv.ShrinkRGBA(ctx, region, cv.Factor(region.Rect.Dx(), region.Rect.Dy(), glareSide))
	if err != nil {
		return pg, err
	}
	scores[1] = cv.Glare(glare)
	occ, err := cv.ShrinkRGBA(ctx, glare, cv.Factor(glare.Rect.Dx(), glare.Rect.Dy(), occlusionSide))
	if err != nil {
		return pg, err
	}
	scores[2] = cv.Occlusion(occ)
	if p.Found {
		scores[3] = p.Outside
	} else {
		whole, err := cv.ShrinkRGBA(ctx, m, cv.Factor(m.Rect.Dx(), m.Rect.Dy(), glareSide))
		if err != nil {
			return pg, err
		}
		if scores[3], err = cv.CutContent(ctx, whole); err != nil {
			return pg, err
		}
	}
	pg.Scores = gen.NewOptScores(gen.Scores{Blur: round(scores[0], 4), Glare: round(scores[1], 4), Occlusion: round(scores[2], 4), Incomplete: round(scores[3], 4)})
	reasons := []gen.QualityReason{}
	for i, r := range QualityReasons() {
		if math.IsNaN(scores[i]) || scores[i] > limits[i] {
			reasons = append(reasons, r)
		}
	}
	pg.Reasons = reasons
	pg.Acceptable = gen.NewOptBool(len(reasons) == 0)
	return pg, nil
}
