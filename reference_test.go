package scan

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gearkit "github.com/ZhijieGears/gearkit/go"

	"github.com/ZhijieGears/scan/internal/casejson"
	"github.com/ZhijieGears/scan/scancheck"
)

// Every binarisation of the cases agrees with each reference's output on the same input and settings: the F-measure
// of the Gear's ink against the reference's ink is at least 0.995 (tests/sources/doxa.json, tests/sources/opencv.json, tests/sources/scikit-image.json; the
// windows differ only at the page's edges, where the Gear keeps the pixels inside it, ./README.md 算法: 二值化).
func TestBinarisationAgreesWithTheReferences(t *testing.T) {
	byNote := map[string]map[string]any{}
	for _, op := range []string{"process", "assessQuality"} {
		for _, c := range readCases(t, filepath.Join("tests", "cases", op+".json")).Cases {
			byNote[fmt.Sprint(c["note"])] = c
		}
	}
	s := serverWith(t, dataDir(t), gearkit.Config{})
	ours := map[string][]byte{}
	for _, name := range []string{"doxa", "opencv", "scikit-image"} {
		b, err := os.ReadFile(filepath.Join("tests", "sources", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var src struct {
			Entries []struct{ Case, Image string } `json:"entries"`
		}
		if err := json.Unmarshal(b, &src); err != nil {
			t.Fatal(err)
		}
		for _, e := range src.Entries {
			c, ok := byNote[e.Case]
			if !ok {
				t.Errorf("%s: no case %q", name, e.Case)
				continue
			}
			p, _ := c["params"].(map[string]any)
			if _, bin := p["binarize"]; !bin || e.Image == "" {
				continue
			}
			out, ok := ours[e.Case]
			if !ok {
				out = processed(t, s, c)
				ours[e.Case] = out
			}
			got, err := scancheck.Decode(out)
			if err != nil {
				t.Fatal(err)
			}
			rb, _ := base64.StdEncoding.DecodeString(e.Image)
			ref, err := png.Decode(bytes.NewReader(rb))
			if err != nil {
				t.Fatal(err)
			}
			v, err := scancheck.Metric("fmeasure", got, ref)
			t.Logf("%s, %s: F %.4f", name, e.Case, v)
			if err != nil || v < 0.995 {
				t.Errorf("%s, %s: F %.4f against the reference %v", name, e.Case, v, err)
			}
		}
	}
}

func processed(t *testing.T, s *httptest.Server, c map[string]any) []byte {
	t.Helper()
	req := map[string]any{}
	if p, ok := c["params"].(map[string]any); ok {
		for k, v := range p {
			req[k] = v
		}
	}
	req["images"] = []any{c["value"]}
	code, _, body, err := post(s.URL+"/process", req)
	var res struct{ Results []map[string]any }
	if err != nil || code != http.StatusOK || casejson.Decode(body, &res) != nil || len(res.Results) != 1 {
		t.Fatalf("%d %s %v", code, body, err)
	}
	pages, _ := res.Results[0]["pages"].([]any)
	pg, _ := pages[0].(map[string]any)
	img, _ := pg["image"].(map[string]any)
	b, err := base64.StdEncoding.DecodeString(fmt.Sprint(img["data"]))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type sourceEntries struct {
	Entries []struct {
		Case  string   `json:"case"`
		Image string   `json:"image"`
		Angle *float64 `json:"angle"`
	} `json:"entries"`
}

func readSource(t *testing.T, name string) sourceEntries {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("tests", "sources", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var s sourceEntries
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func casesByNote(t *testing.T, op string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, c := range readCases(t, filepath.Join("tests", "cases", op+".json")).Cases {
		out[fmt.Sprint(c["note"])] = c
	}
	return out
}

// The skew the Gear measures on every deskew case is within 0.1° of Leptonica 1.87.0's (tests/sources/leptonica.json);
// on the blank page neither finds one.
func TestDeskewAgreesWithLeptonica(t *testing.T) {
	cs := casesByNote(t, "process")
	s := serverWith(t, dataDir(t), gearkit.Config{})
	for _, e := range readSource(t, "leptonica").Entries {
		if !strings.HasPrefix(e.Case, "deskew:") {
			continue
		}
		code, _, body, err := post(s.URL+"/process", map[string]any{"images": []any{cs[e.Case]["value"]}, "deskew": map[string]any{}})
		var res struct {
			Results []struct {
				Pages []struct {
					Deskew struct {
						Angle      float64 `json:"angle"`
						Confidence float64 `json:"confidence"`
					} `json:"deskew"`
				} `json:"pages"`
			} `json:"results"`
		}
		if err != nil || code != http.StatusOK || json.Unmarshal(body, &res) != nil || len(res.Results) != 1 || len(res.Results[0].Pages) != 1 {
			t.Fatalf("%s: %d %s %v", e.Case, code, body, err)
		}
		d := res.Results[0].Pages[0].Deskew
		if e.Angle == nil {
			if d.Confidence != 0 {
				t.Errorf("%s: Leptonica finds no skew, the Gear %v", e.Case, d)
			}
			continue
		}
		if math.Abs(d.Angle-*e.Angle) > 0.1 {
			t.Errorf("%s: %.3f°, Leptonica %.3f°", e.Case, d.Angle, *e.Angle)
		}
	}
}

// The perspective correction of the corners given agrees with OpenCV 5.1's warpPerspective to the same size
// (tests/sources/opencv.json): at least 30 dB. OpenCV puts the corners on pixel centres, the Gear on pixel corners
// (contract/openapi.yaml, info), half a pixel apart; on the case shrunk to 210 by 297 that alone costs about 33 dB.
func TestRectifyAgreesWithOpenCV(t *testing.T) {
	cs := casesByNote(t, "process")
	s := serverWith(t, dataDir(t), gearkit.Config{})
	n := 0
	for _, e := range readSource(t, "opencv").Entries {
		if !strings.HasPrefix(e.Case, "crop: ") {
			continue
		}
		n++
		got, err := scancheck.Decode(processed(t, s, cs[e.Case]))
		if err != nil {
			t.Fatal(err)
		}
		rb, _ := base64.StdEncoding.DecodeString(e.Image)
		ref, err := png.Decode(bytes.NewReader(rb))
		if err != nil {
			t.Fatal(err)
		}
		if v, err := scancheck.Metric("psnr", got, ref); err != nil || v < 30 {
			t.Errorf("%s: %.1f dB against OpenCV %v", e.Case, v, err)
		}
	}
	if n == 0 {
		t.Error("no OpenCV output for a crop case")
	}
}

// Leptonica 1.87.0's background normalisation (tests/sources/leptonica.json) meets the shadow case's own check
// against the page without its shadow, as the Gear's does: the case asks what the method gives.
func TestShadowReferenceMeetsTheCase(t *testing.T) {
	cs := casesByNote(t, "process")
	for _, e := range readSource(t, "leptonica").Entries {
		if e.Image == "" {
			continue
		}
		pages, _ := cs[e.Case]["pages"].([]any)
		pg, _ := pages[0].(map[string]any)
		spec, _ := pg["image"].(map[string]any)
		rb, _ := base64.StdEncoding.DecodeString(e.Image)
		got, err := png.Decode(bytes.NewReader(rb))
		if err != nil {
			t.Fatal(err)
		}
		tb, _ := base64.StdEncoding.DecodeString(fmt.Sprint(spec["ref"]))
		truth, err := png.Decode(bytes.NewReader(tb))
		if err != nil {
			t.Fatal(err)
		}
		min, _ := scancheck.Num(spec["min"])
		if v, err := scancheck.Metric(fmt.Sprint(spec["metric"]), got, truth); err != nil || v < min {
			t.Errorf("%s: Leptonica %.1f, the case asks %v", e.Case, v, min)
		}
	}
}
