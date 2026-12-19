// Package opencv runs opencv.wasm, OpenCV 5.1.0's core, imgproc and geometry built for WebAssembly by wasm/build.sh,
// through gearkit's wasmpool (gearkit/go v0.9.0), with WebAssembly exception handling as wazero v1.12.0 runs it: the
// candidates OpenCV@wasm of the parts 透视矫正, 去噪, 增强 and 去阴影, with the calls of the native ones
// (bench/native/scan_parts.py).
package opencv

import (
	"context"
	_ "embed"
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"

	"github.com/ZhijieGears/gearkit/go/wasmpool"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/ZhijieGears/scan/bench/kit"
)

//go:embed opencv.wasm
var wasm []byte

var pool = sync.OnceValues(func() (*wasmpool.Pool, error) {
	return wasmpool.New(wasm, wasmpool.Config{
		Name: "opencv.wasm", Alloc: "cv_alloc", Free: "cv_free",
		Exports:   []string{"cv_warp", "cv_median", "cv_enhance", "cv_shadow"},
		Instances: runtime.GOMAXPROCS(0), Features: experimental.CoreFeaturesExceptionHandling,
	})
})

type input struct {
	p       *wasmpool.Pool
	pix     []byte
	w, h    int
	ch      int
	extra   []byte
	ow, oh  int
	args    []uint64
	outSize int
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func rgba(m *image.RGBA) []byte {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	pix := make([]byte, 0, 4*w*h)
	for y := range h {
		pix = append(pix, m.Pix[y*m.Stride:y*m.Stride+4*w]...)
	}
	return pix
}

func PrepareWarp(c map[string]any) any {
	wp := kit.WarpOf(c)
	q := make([]byte, 32)
	for i, p := range wp.Q {
		binary.LittleEndian.PutUint32(q[8*i:], math.Float32bits(float32(p.X)))
		binary.LittleEndian.PutUint32(q[8*i+4:], math.Float32bits(float32(p.Y)))
	}
	return input{p: must(pool()), pix: rgba(wp.M), w: wp.M.Rect.Dx(), h: wp.M.Rect.Dy(), ch: 4, extra: q, ow: wp.W, oh: wp.H, outSize: 4 * wp.W * wp.H}
}

func PrepareImage(c map[string]any) any {
	m := kit.Image(c)
	w, h := m.Rect.Dx(), m.Rect.Dy()
	return input{p: must(pool()), pix: rgba(m), w: w, h: h, ch: 4, ow: w, oh: h, outSize: 4 * w * h}
}

func PrepareEnhance(c map[string]any) any {
	m := kit.Image(c)
	w, h := m.Rect.Dx(), m.Rect.Dy()
	clahe := uint64(0)
	if kit.Sub(kit.Params(c), "enhance")["method"] == "clahe" {
		clahe = 1
	}
	return input{p: must(pool()), pix: kit.Gray(m).Pix, w: w, h: h, ch: 1, ow: w, oh: h, args: []uint64{clahe}, outSize: w * h}
}

func run(in any, name string) any {
	j, _ := in.(input)
	ctx := context.Background()
	var out []byte
	err := j.p.With(ctx, nil, func(i *wasmpool.Instance) error {
		src, err := i.Put(ctx, j.pix, 0)
		if err != nil {
			return err
		}
		dst, err := i.Put(ctx, nil, j.outSize)
		if err != nil {
			i.Release(ctx, src)
			return err
		}
		defer i.Release(ctx, src, dst)
		args := []uint64{uint64(src.P), uint64(j.w), uint64(j.h)}
		switch name {
		case "cv_warp":
			q, err := i.Put(ctx, j.extra, 0)
			if err != nil {
				return err
			}
			defer i.Release(ctx, q)
			args = append(args, uint64(q.P), uint64(j.ow), uint64(j.oh))
		case "cv_enhance":
			args = append(args, j.args...)
		case "cv_shadow":
			args = append(args, uint64(max(15, int(math.Round(0.04*float64(min(j.w, j.h)))))))
		}
		args = append(args, uint64(dst.P))
		if _, err := i.Func(name).Call(ctx, args...); err != nil {
			return err
		}
		out, err = i.Read(dst, dst.N)
		return err
	})
	if err != nil {
		panic(err)
	}
	if j.ch == 1 {
		m := image.NewGray(image.Rect(0, 0, j.ow, j.oh))
		copy(m.Pix, out)
		return m
	}
	return &image.RGBA{Pix: out, Stride: 4 * j.ow, Rect: image.Rect(0, 0, j.ow, j.oh)}
}

func Warp(in any) any { return run(in, "cv_warp") }

func Median(in any) any { return run(in, "cv_median") }

func Enhance(in any) any { return run(in, "cv_enhance") }

func Shadow(in any) any { return run(in, "cv_shadow") }
