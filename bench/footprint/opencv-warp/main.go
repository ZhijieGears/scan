package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/opencv"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("透视矫正", opencv.PrepareWarp, opencv.Warp) }
