// Command geninputs writes the large inputs of bench/inputs as PNG files into a directory, for the candidates in
// other languages (bench/native/scan_parts.py): go run ./geninputs <dir>
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/ZhijieGears/scan/bench/inputs"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./geninputs <dir>")
		os.Exit(2)
	}
	for _, l := range inputs.All() {
		c, err := l.Case("..")
		if err == nil {
			m, _ := c["pixels"].(*image.RGBA)
			err = write(filepath.Join(os.Args[1], l.Name+".png"), m)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func write(path string, m *image.RGBA) error {
	f, err := os.Create(path) //nolint:gosec // the directory the caller gave
	if err != nil {
		return err
	}
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, m); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
