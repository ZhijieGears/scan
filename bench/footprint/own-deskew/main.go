package main

import (
	"github.com/ZhijieGears/scan/bench/adapt/own"
	"github.com/ZhijieGears/scan/bench/footprint/measure"
)

func main() { measure.Run("纠偏", own.PrepareImage, own.Deskew) }
