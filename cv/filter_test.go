package cv

import (
	"context"
	"image"
	"math/rand/v2"
	"slices"
	"testing"
)

func randomRGBA(w, h int, seed uint64) *image.RGBA {
	r := rand.New(rand.NewPCG(seed, 1))
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = uint8(r.IntN(256)) //nolint:gosec // a level
		if i%4 == 3 {
			m.Pix[i] = 0xFF
		}
	}
	return m
}

// The medians equal the window sorted, edges repeated as OpenCV 5.1 medianBlur repeats them.
func TestMedianMatchesSorting(t *testing.T) {
	for _, size := range [][2]int{{1, 1}, {3, 2}, {7, 5}, {13, 9}} {
		m := randomRGBA(size[0], size[1], uint64(size[0]))
		for _, r := range []int{1, 2} {
			got, err := Median(context.Background(), m, r)
			if err != nil {
				t.Fatal(err)
			}
			w, h := size[0], size[1]
			for y := range h {
				for x := range w {
					for c := range 3 {
						var win []uint8
						for dy := -r; dy <= r; dy++ {
							for dx := -r; dx <= r; dx++ {
								xx, yy := min(w-1, max(0, x+dx)), min(h-1, max(0, y+dy))
								win = append(win, m.Pix[yy*m.Stride+4*xx+c])
							}
						}
						slices.Sort(win)
						if want := win[len(win)/2]; got.Pix[y*got.Stride+4*x+c] != want {
							t.Fatalf("%dx%d r %d at (%d, %d, %d): %d, want %d", w, h, r, x, y, c, got.Pix[y*got.Stride+4*x+c], want)
						}
					}
				}
			}
		}
	}
}

// MinMax equals the brute-force max or min over the window clipped to the plane (van Herk (1992)).
func TestMinMaxMatchesBruteForce(t *testing.T) {
	src := randomRGBA(11, 6, 7)
	for _, r := range []int{1, 3, 8} {
		for _, isMax := range []bool{true, false} {
			g := NewGray(11, 6)
			for i := range g.Pix {
				g.Pix[i] = src.Pix[4*i]
			}
			want := NewGray(11, 6)
			for y := range 6 {
				for x := range 11 {
					v := g.Pix[y*11+x]
					for yy := max(0, y-r); yy <= min(5, y+r); yy++ {
						for xx := max(0, x-r); xx <= min(10, x+r); xx++ {
							if u := g.Pix[yy*11+xx]; (isMax && u > v) || (!isMax && u < v) {
								v = u
							}
						}
					}
					want.Pix[y*11+x] = v
				}
			}
			MinMax(g, r, isMax)
			if !slices.Equal(g.Pix, want.Pix) {
				t.Errorf("r %d max %v: %v, want %v", r, isMax, g.Pix, want.Pix)
			}
		}
	}
}
