// Package leptonica runs leptonica.wasm, Leptonica 1.87.0 built for WebAssembly by wasm/build.sh, through gearkit's
// wasmpool (gearkit/go v0.9.0): the candidates Leptonica@wasm of the parts 纠偏, 去阴影 and 去噪, with the settings of the
// native ones (bench/native/leptonica/scan_lept.c).
package leptonica

import (
	"context"
	_ "embed"
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"

	"github.com/ZhijieGears/gearkit/go/wasmpool"

	"github.com/ZhijieGears/scan/bench/kit"
)

//go:embed leptonica.wasm
var wasm []byte

var pool = sync.OnceValues(func() (*wasmpool.Pool, error) {
	return wasmpool.New(wasm, wasmpool.Config{
		Name: "leptonica.wasm", Alloc: "lw_alloc", Free: "lw_free", Exports: []string{"lw_deskew", "lw_shadow", "lw_median"},
		Instances: runtime.GOMAXPROCS(0),
	})
})

type input struct {
	p   *wasmpool.Pool
	pix []byte
	w   int
	h   int
}

func prepare(c map[string]any, gray bool) any {
	p, err := pool()
	if err != nil {
		panic(err)
	}
	m := kit.Image(c)
	w, h := m.Rect.Dx(), m.Rect.Dy()
	if gray {
		return input{p, kit.Gray(m).Pix, w, h}
	}
	pix := make([]byte, 0, 4*w*h)
	for y := range h {
		pix = append(pix, m.Pix[y*m.Stride:y*m.Stride+4*w]...)
	}
	return input{p, pix, w, h}
}

func PrepareDeskew(c map[string]any) any { return prepare(c, true) }

func PrepareShadow(c map[string]any) any { return prepare(c, false) }

func PrepareMedian(c map[string]any) any { return prepare(c, false) }

func call(in input, name string, outN int, read func(out []byte, pix []byte)) error {
	ctx := context.Background()
	return in.p.With(ctx, nil, func(i *wasmpool.Instance) error {
		src, err := i.Put(ctx, in.pix, 0)
		if err != nil {
			return err
		}
		res, err := i.Put(ctx, nil, max(outN, 1))
		if err != nil {
			i.Release(ctx, src)
			return err
		}
		defer i.Release(ctx, src, res)
		args := []uint64{uint64(src.P), uint64(in.w), uint64(in.h)}
		if name == "lw_deskew" {
			args = append(args, uint64(res.P))
		}
		r, err := i.Func(name).Call(ctx, args...)
		if err != nil {
			return err
		}
		if r[0] != 0 {
			read(nil, nil)
			return nil
		}
		out, err := i.Read(res, uint32(outN))
		if err != nil {
			return err
		}
		pix, err := i.Read(src, uint32(len(in.pix)))
		if err != nil {
			return err
		}
		read(out, pix)
		return nil
	})
}

func Deskew(in any) any {
	j, _ := in.(input)
	s := kit.Skew{Angle: math.NaN()}
	err := call(j, "lw_deskew", 8, func(out, _ []byte) {
		if out != nil {
			s.Angle = float64(math.Float32frombits(binary.LittleEndian.Uint32(out)))
		}
	})
	if err != nil {
		panic(err)
	}
	return s
}

func Shadow(in any) any { return inPlace(in, "lw_shadow") }

func Median(in any) any { return inPlace(in, "lw_median") }

func inPlace(in any, name string) any {
	j, _ := in.(input)
	var m *image.RGBA
	err := call(j, name, 0, func(_, pix []byte) {
		if pix != nil {
			m = &image.RGBA{Pix: pix, Stride: 4 * j.w, Rect: image.Rect(0, 0, j.w, j.h)}
		}
	})
	if err != nil {
		panic(err)
	}
	return m
}
