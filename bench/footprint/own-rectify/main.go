package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("透视矫正", own.PrepareWarp, own.Rectify) }
