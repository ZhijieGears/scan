// Package inputs builds the large inputs of the bench: case images scaled up bilinearly to the sizes of real pages
// and photos, with the expectations that survive the scaling (README.md, 候选与选择).
package inputs

import (
	"encoding/base64"
	"fmt"
	"image"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"

	"github.com/ZhijieGears/scan/internal/casejson"
	"github.com/ZhijieGears/scan/scancheck"
)

type Large struct {
	Name, File, Note string
	Factor           float64
}

// All lists the large inputs: an A4 page at about 300 dpi for the page steps, a 12-megapixel photo for the photo
// steps.
func All() []Large {
	return []Large{
		{"deskew", "process.json", "deskew: Latin scan turned 6.5°", 5},
		{"crop", "process.json", "crop: perspective from the corners given", 6.25},
		{"binarize", "process.json", "binarize: sauvola under uneven light", 6},
		{"denoise", "process.json", "denoise: salt-and-pepper noise on 4 % of the pixels", 6},
		{"enhance", "process.json", "enhance: clahe", 6},
		{"shadow", "process.json", "shadow: the paper becomes white and the shadow goes", 6},
		{"page", "detectPage.json", "a page on a dark desk", 6.25},
		{"blur", "assessQuality.json", "a sharp scan is acceptable", 6},
	}
}

func Find(name string) (Large, error) {
	for _, l := range All() {
		if l.Name == name {
			return l, nil
		}
	}
	return Large{}, fmt.Errorf("no large input %q", name)
}

// Case is the case of l with its image scaled up under "pixels" and "factor"; "value" is dropped.
func (l Large) Case(root string) (map[string]any, error) {
	b, err := os.ReadFile(filepath.Join(root, "tests", "cases", l.File))
	if err != nil {
		return nil, err
	}
	var f struct {
		Cases []map[string]any `json:"cases"`
	}
	if err := casejson.Decode(b, &f); err != nil {
		return nil, err
	}
	for _, c := range f.Cases {
		if c["note"] != l.Note {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(fmt.Sprint(c["value"]))
		if err != nil {
			return nil, err
		}
		m, err := scancheck.Decode(raw)
		if err != nil {
			return nil, err
		}
		w, h := int(float64(m.Rect.Dx())*l.Factor+0.5), int(float64(m.Rect.Dy())*l.Factor+0.5)
		big := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.BiLinear.Scale(big, big.Rect, m, m.Rect, draw.Src, nil)
		out := map[string]any{}
		for k, v := range c {
			out[k] = v
		}
		delete(out, "value")
		out["note"] = "large: " + l.Note
		out["pixels"] = big
		out["factor"] = l.Factor
		return out, nil
	}
	return nil, fmt.Errorf("%s: no case %q", l.File, l.Note)
}
