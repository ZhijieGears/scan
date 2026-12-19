//go:build !race

package scan

import (
	"context"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"testing"
	"time"

	"github.com/ZhijieGears/scan/gen"
	"github.com/ZhijieGears/scan/ops"
)

// The live memory of a page while it is processed (./README.md, 上限、内存与时间): the peak of the heap's objects above
// where it stood, sampled every millisecond with the collector at GOGC 5 so that dead objects do not count, for a
// 24-megapixel page through every step. The race detector's own allocations would count too, so this runs without
// it.
func TestMemoryPerPixel(t *testing.T) {
	const w, h = 6000, 4000
	img := page(t, w, h)
	defer debug.SetGCPercent(debug.SetGCPercent(5))
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	read := func() uint64 {
		metrics.Read(sample)
		return sample[0].Value.Uint64()
	}
	base := read()
	var peak uint64
	var mu sync.Mutex
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				v := read()
				mu.Lock()
				peak = max(peak, v)
				mu.Unlock()
			}
		}
	})
	req := &gen.ProcessRequest{
		Images:   gen.Images{img},
		Deskew:   gen.NewOptDeskewStep(gen.DeskewStep{}),
		Shadow:   gen.NewOptShadowStep(gen.ShadowStep{}),
		Denoise:  gen.NewOptDenoiseStep(gen.DenoiseStep{}),
		Enhance:  gen.NewOptEnhanceStep(gen.EnhanceStep{}),
		Binarize: gen.NewOptBinarizeStep(gen.BinarizeStep{}),
	}
	res, err := ops.Process(context.Background(), req, img, ops.DefaultLimits())
	close(done)
	wg.Wait()
	if err != nil || !res.Valid {
		t.Fatalf("%+v %v", res.Problems, err)
	}
	perPixel := float64(peak-base) / (w * h)
	t.Logf("peak %d B above %d B, %.1f B per pixel", peak-base, base, perPixel)
	if perPixel > 10.5 {
		t.Errorf("%.1f bytes per pixel", perPixel)
	}
}
