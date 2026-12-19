package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/leptonica"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("去噪", leptonica.PrepareMedian, leptonica.Median) }
