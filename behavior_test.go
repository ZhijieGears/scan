package scan

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	gearkit "github.com/ZhijieGears/gearkit/go"
	"go.yaml.in/yaml/v4"

	"github.com/ZhijieGears/scan/gen"
	"github.com/ZhijieGears/scan/ops"
)

// The extensible enums the Gear defines in code are those of contract/openapi.yaml (launchpad gears/README.md
// section 2.2: ogen v1.27.0 generates no constants for x-extensible-enum).
func TestExtensibleEnumsMatchTheContract(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("contract", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Enum []string `yaml:"x-extensible-enum"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	strs := func(v any) []string {
		var out []string
		switch x := v.(type) {
		case []gen.QualityReason:
			for _, s := range x {
				out = append(out, string(s))
			}
		case []gen.PageReason:
			for _, s := range x {
				out = append(out, string(s))
			}
		case []gen.ValueProblem:
			for _, s := range x {
				out = append(out, string(s))
			}
		}
		return out
	}
	for name, got := range map[string][]string{
		"QualityReason": strs(ops.QualityReasons()),
		"PageReason":    strs(ops.PageReasons()),
		"ValueProblem":  strs(ops.ValueProblems()),
	} {
		if want := doc.Components.Schemas[name].Enum; !slices.Equal(got, want) {
			t.Errorf("%s: code %v, contract %v", name, got, want)
		}
	}
}

// page is a white page of w by h pixels with a black rule every 40 rows, as a PNG in base64: large in pixels and
// small as a file.
func page(t *testing.T, w, h int) string {
	t.Helper()
	m := image.NewGray(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = 0xF0
	}
	for y := 20; y < h; y += 40 {
		for x := w / 10; x < w*9/10; x++ {
			m.Pix[y*w+x], m.Pix[(y+1)*w+x] = 0x10, 0x10
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func problemCodes(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return p
}

// A spent time budget ends the request with gear.timeout, retryable, soon after the deadline (contract/openapi.yaml,
// info: the budget is checked while every step runs).
func TestDeadlineEndsTheRequest(t *testing.T) {
	s := serverWith(t, dataDir(t), gearkit.Config{})
	body, err := json.Marshal(map[string]any{
		"images": []string{page(t, 4000, 3000)}, "shadow": map[string]any{}, "denoise": map[string]any{"radius": 3},
		"enhance": map[string]any{"method": "clahe"}, "binarize": map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, s.URL+"/process", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Gear-Timeout", "100")
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	took := time.Since(start)
	p := problemCodes(t, out)
	if resp.StatusCode != http.StatusGatewayTimeout || p["code"] != gearkit.CodeTimeout || p["retryable"] != true {
		t.Errorf("%d %s", resp.StatusCode, out)
	}
	// Decoding the 12-megapixel page is not interrupted; the steps stop within a few rows of the deadline.
	if took > 3*time.Second {
		t.Errorf("answered after %v", took)
	}
}

// An image over the configured limits is a problem of that image, found before decoding, and limits outside their
// bounds keep the Gear from starting (gear.yaml config limits).
func TestConfigLimitsAreEnforced(t *testing.T) {
	for _, raw := range []string{`{"limits": {"pixels": 0}}`, `{"limits": {"side": "x"}}`, `{"limits": {"nope": 1}}`} {
		if _, _, err := New("", gearkit.Config{Raw: json.RawMessage(raw)}); err == nil {
			t.Errorf("%s: accepted", raw)
		}
	}
	s := serverWith(t, dataDir(t), gearkit.Config{Raw: json.RawMessage(`{"limits": {"pixels": 10000}}`)})
	code, _, body, err := post(s.URL+"/quality", map[string]any{"images": []string{page(t, 200, 100)}})
	var res struct{ Results []map[string]any }
	if err != nil || code != http.StatusOK || json.Unmarshal(body, &res) != nil || len(res.Results) != 1 {
		t.Fatalf("%d %s %v", code, body, err)
	}
	if got := res.Results[0]["problems"]; !slices.Equal(toStrings(got), []string{"pixels"}) {
		t.Errorf("problems %v", got)
	}
	code, _, body, err = post(s.URL+"/process", map[string]any{"images": []string{page(t, 80, 100)}, "crop": map[string]any{
		"corners": []any{map[string]any{"x": 0, "y": 0}, map[string]any{"x": 80, "y": 0}, map[string]any{"x": 80, "y": 100}, map[string]any{"x": 0, "y": 100}},
		"width":   200, "height": 200,
	}})
	if err != nil || code != http.StatusOK || json.Unmarshal(body, &res) != nil {
		t.Fatalf("%d %s %v", code, body, err)
	}
	pages, _ := res.Results[0]["pages"].([]any)
	first := map[string]any{}
	if len(pages) == 1 {
		first, _ = pages[0].(map[string]any)
	}
	if !slices.Equal(toStrings(first["problems"]), []string{"pixels"}) {
		t.Errorf("an output over the limit: %s", body)
	}
}

func toStrings(v any) []string {
	l, _ := v.([]any)
	out := make([]string, len(l))
	for i, s := range l {
		out[i], _ = s.(string)
	}
	return out
}
