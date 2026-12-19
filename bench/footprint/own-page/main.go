package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("页面边缘检测", own.PrepareImage, own.FindPage) }
