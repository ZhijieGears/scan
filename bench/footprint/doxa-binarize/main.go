package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/doxa"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("二值化", doxa.Prepare, doxa.Binarize) }
