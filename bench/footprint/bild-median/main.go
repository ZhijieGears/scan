package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/bild"
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("去噪", own.PrepareImage, bild.Median) }
