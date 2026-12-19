package scan

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"

	gearkit "github.com/ZhijieGears/gearkit/go"
	imgops "github.com/ZhijieGears/image/ops"

	"github.com/ZhijieGears/scan/gen"
	"github.com/ZhijieGears/scan/ops"
)

//go:embed gear.yaml
var Manifest []byte

type Gear struct {
	limits imgops.Limits
}

var _ gen.Handler = (*Gear)(nil)

// New builds the Gear; it has no data and no load units (launchpad gears/README.md section 2.5): its algorithms
// build nothing ahead of a call.
func New(dataDir string, c gearkit.Config) (*Gear, *gearkit.Units, error) {
	var cfg struct {
		Limits json.RawMessage `json:"limits"`
	}
	if len(c.Raw) > 0 {
		if err := json.Unmarshal(c.Raw, &cfg); err != nil {
			return nil, nil, err
		}
	}
	l, err := parseLimits(cfg.Limits)
	if err != nil {
		return nil, nil, err
	}
	units := gearkit.NewUnits(c)
	if _, err := units.Data(dataDir, Manifest); err != nil {
		return nil, nil, err
	}
	g := &Gear{limits: l}
	if err := units.Start(); err != nil {
		return nil, nil, err
	}
	return g, units, nil
}

func parseLimits(raw json.RawMessage) (imgops.Limits, error) {
	l := ops.DefaultLimits()
	if len(raw) == 0 {
		return l, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		return l, errors.New("config limits: " + err.Error())
	}
	if l.FileBytes < 1 || l.Pixels < 1 || l.Side < 1 || l.Pages < 1 {
		return l, errors.New("config limits: every limit must be at least 1")
	}
	return l, nil
}

func Open(dataDir string, c gearkit.Config) (http.Handler, error) {
	g, _, err := New(dataDir, c)
	if err != nil {
		return nil, err
	}
	return Handler(g)
}

func (g *Gear) Process(ctx context.Context, req *gen.ProcessRequest) (*gen.ProcessOK, error) {
	out := make([]gen.ProcessResult, len(req.Images))
	for i, b := range req.Images {
		r, err := ops.Process(ctx, req, b, g.limits)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return &gen.ProcessOK{Results: out}, nil
}

func (g *Gear) DetectPage(ctx context.Context, req *gen.DetectPageRequest) (*gen.DetectPageOK, error) {
	out := make([]gen.DetectPageResult, len(req.Images))
	for i, b := range req.Images {
		r, err := ops.DetectPage(ctx, req, b, g.limits)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return &gen.DetectPageOK{Results: out}, nil
}

func (g *Gear) AssessQuality(ctx context.Context, req *gen.AssessQualityRequest) (*gen.AssessQualityOK, error) {
	out := make([]gen.QualityResult, len(req.Images))
	for i, b := range req.Images {
		r, err := ops.AssessQuality(ctx, req, b, g.limits)
		if err != nil {
			return nil, err
		}
		out[i] = r
	}
	return &gen.AssessQualityOK{Results: out}, nil
}

func (g *Gear) NewError(ctx context.Context, err error) *gen.ProblemStatusCode {
	var p gearkit.Problem
	if re := (*ops.RequestError)(nil); errors.As(err, &re) {
		p = gearkit.Problem{Status: http.StatusBadRequest, Code: gearkit.CodeInvalidRequest, Detail: re.Detail}
	} else {
		p = gearkit.ProblemFor(ctx, err)
	}
	return &gen.ProblemStatusCode{StatusCode: p.Status, Response: gen.Problem{
		Type: "about:blank", Status: p.Status, Code: p.Code, Retryable: p.Retryable,
		Detail: gen.NewOptString(p.Detail),
	}}
}

func Handler(g *Gear) (http.Handler, error) {
	return gen.NewServer(g,
		gen.WithErrorHandler(gearkit.ErrorHandler),
		gen.WithNotFound(gearkit.NotFound),
		gen.WithMethodNotAllowed(gearkit.MethodNotAllowed),
	)
}
