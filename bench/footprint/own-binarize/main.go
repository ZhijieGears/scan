package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("二值化", own.PrepareBin, own.Binarize) }
