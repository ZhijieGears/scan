package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/opencv"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("去阴影", opencv.PrepareImage, opencv.Shadow) }
