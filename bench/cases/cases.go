package cases

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ZhijieGears/scan/bench/inputs"

	"github.com/ZhijieGears/scan/internal/casejson"
)

type Source struct {
	File     string
	Select   func(c map[string]any) bool
	Generate func() []map[string]any
}

func prefix(p string) func(c map[string]any) bool {
	return func(c map[string]any) bool { return strings.HasPrefix(fmt.Sprint(c["note"]), p) }
}

func notes(ns ...string) func(c map[string]any) bool {
	return func(c map[string]any) bool { return slices.Contains(ns, fmt.Sprint(c["note"])) }
}

// large is the large input of bench/inputs by its name, read from the module root two directories above bench/'s
// packages and programs.
func large(name string) func() []map[string]any {
	return func() []map[string]any {
		l, err := inputs.Find(name)
		if err != nil {
			panic(err)
		}
		for _, root := range []string{"..", filepath.Join("..", "..")} {
			if c, err := l.Case(root); err == nil {
				return []map[string]any{c}
			}
		}
		panic("no tests/cases above " + name)
	}
}

// Sources are the cases of each part: those of tests/cases for the step, and one large input.
var Sources = map[string]Source{
	"纠偏":     {File: "process.json", Select: prefix("deskew: "), Generate: large("deskew")},
	"透视矫正":   {File: "process.json", Select: notes("crop: perspective from the corners given"), Generate: large("crop")},
	"去噪":     {File: "process.json", Select: prefix("denoise: "), Generate: large("denoise")},
	"增强":     {File: "process.json", Select: prefix("enhance: "), Generate: large("enhance")},
	"二值化":    {File: "process.json", Select: prefix("binarize: "), Generate: large("binarize")},
	"去阴影":    {File: "process.json", Select: notes("shadow: the paper becomes white and the shadow goes"), Generate: large("shadow")},
	"页面边缘检测": {File: "detectPage.json", Select: func(c map[string]any) bool { return Params(c) == nil }, Generate: large("page")},
	"模糊判定": {File: "assessQuality.json", Select: func(c map[string]any) bool {
		_, ok := c["pages"]
		return ok && strings.Contains(fmt.Sprint(c["note"]), "scan")
	}, Generate: large("blur")},
}

func Params(c map[string]any) map[string]any {
	p, _ := c["params"].(map[string]any)
	return p
}

func Of(part string) (Source, error) {
	s, ok := Sources[part]
	if !ok {
		return Source{}, fmt.Errorf("no case source for part %q in bench/cases", part)
	}
	return s, nil
}

func (s Source) Read(part, root string) ([]map[string]any, []string, error) {
	var out []map[string]any
	var echo []string
	if s.File != "" {
		b, err := os.ReadFile(filepath.Join(root, "tests", "cases", s.File))
		if err != nil {
			return nil, nil, err
		}
		var f struct {
			Echo  []string         `json:"echo"`
			Cases []map[string]any `json:"cases"`
		}
		if err := casejson.Decode(b, &f); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", s.File, err)
		}
		echo = f.Echo
		for _, c := range f.Cases {
			c = casejson.ForBuild(c)
			if s.Select == nil || s.Select(c) {
				out = append(out, c)
			}
		}
	}
	if s.Generate != nil {
		out = append(out, s.Generate()...)
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("%s: no cases selected from the file %q and none generated", part, s.File)
	}
	return out, echo, nil
}
