package scan

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
