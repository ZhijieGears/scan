package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/gift"
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("去噪", own.PrepareImage, gift.Median) }
