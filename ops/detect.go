package ops

import (
	"context"
	"image"

	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/cv"
	"github.com/ZhijieGears/scan/gen"
)

func DetectPage(ctx context.Context, req *gen.DetectPageRequest, b64 string, l imgops.Limits) (gen.DetectPageResult, error) {
	res := gen.DetectPageResult{Problems: []gen.ValueProblem{}, Pages: []gen.DetectedPage{}}
	out := outputOf(req.Output)
	minConf := req.MinConfidence.Or(DefaultMinConfidence)
	in, problems, err := source(ctx, b64, l, req.Pages, int(req.Rotate.Or(gen.Rotate0)), func(n int, m *image.RGBA) error {
		pg := gen.DetectedPage{Page: n, Problems: []gen.ValueProblem{}, Width: m.Rect.Dx(), Height: m.Rect.Dy(), Valid: true}
		p, err := cv.FindPage(ctx, m, minConf)
		if err != nil {
			return err
		}
		pg.Found = found(p)
		if p.Found && req.Crop.Or(false) {
			w, h := cv.RectSize(p.Corners, m.Rect.Dx(), m.Rect.Dy())
			if pr := sizeProblem(l, w, h); pr != nil {
				pg.Valid, pg.Problems = false, pr
			} else {
				r, err := cv.Rectify(ctx, m, p.Corners, w, h, cv.White)
				if err != nil {
					return err
				}
				img, pr, err := encode(r, out)
				if err != nil {
					return err
				}
				if pr != nil {
					pg.Valid, pg.Problems = false, pr
				} else {
					pg.Image = gen.NewOptOutImage(img)
				}
			}
		}
		res.Pages = append(res.Pages, pg)
		return nil
	}, func(n int, p gen.ValueProblem) {
		res.Pages = append(res.Pages, gen.DetectedPage{Page: n, Problems: []gen.ValueProblem{p}, Found: gen.Found{}})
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
