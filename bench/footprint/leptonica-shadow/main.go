package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/leptonica"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("去阴影", leptonica.PrepareShadow, leptonica.Shadow) }
