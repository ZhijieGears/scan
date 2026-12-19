// Package doxa runs doxa.wasm, doxa 0.9.9 built for WebAssembly by wasm/build.sh, through gearkit's wasmpool
// (gearkit/go v0.9.0): the candidate doxa@wasm of the part 二值化.
package doxa

import (
	"context"
	_ "embed"
	"runtime"
	"sync"

	"github.com/ZhijieGears/gearkit/go/wasmpool"
	"github.com/tetratelabs/wazero/api"

	"github.com/ZhijieGears/scan/bench/kit"
	"github.com/ZhijieGears/scan/cv"
)

//go:embed doxa.wasm
var wasm []byte

var pool = sync.OnceValues(func() (*wasmpool.Pool, error) {
	return wasmpool.New(wasm, wasmpool.Config{
		Name: "doxa.wasm", Alloc: "dx_alloc", Free: "dx_free", Exports: []string{"dx_binarize"},
		Instances: runtime.GOMAXPROCS(0),
	})
})

type input struct {
	p *wasmpool.Pool
	b kit.Bin
}

func Prepare(c map[string]any) any {
	p, err := pool()
	if err != nil {
		panic(err)
	}
	return input{p, kit.BinOf(c)}
}

func Binarize(in any) any {
	j, _ := in.(input)
	method := map[string]uint64{"otsu": 0, "sauvola": 1, "wolf": 2}[j.b.Method]
	g := j.b.G
	out := cv.NewGray(g.W, g.H)
	ctx := context.Background()
	err := j.p.With(ctx, nil, func(i *wasmpool.Instance) error {
		src, err := i.Put(ctx, g.Pix, 0)
		if err != nil {
			return err
		}
		dst, err := i.Put(ctx, nil, len(g.Pix))
		if err != nil {
			i.Release(ctx, src)
			return err
		}
		defer i.Release(ctx, src, dst)
		_, err = i.Func("dx_binarize").Call(ctx, method, uint64(src.P), uint64(g.W), uint64(g.H), uint64(j.b.Win),
			api.EncodeF64(j.b.K), uint64(dst.P))
		if err != nil {
			return err
		}
		b, err := i.Read(dst, dst.N)
		copy(out.Pix, b)
		return err
	})
	if err != nil {
		panic(err)
	}
	return out
}
