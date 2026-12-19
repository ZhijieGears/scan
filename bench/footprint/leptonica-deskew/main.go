package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/leptonica"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("纠偏", leptonica.PrepareDeskew, leptonica.Deskew) }
