package main

import (
	"os"

	gearkit "github.com/ZhijieGears/gearkit/go"

	"github.com/ZhijieGears/scan"
)

var version = "dev"

func main() {
	os.Exit(gearkit.Main(gearkit.Gear{
		Name: "scan", Version: version, Manifest: scan.Manifest, Open: scan.Open,
	}, os.Args[1:], os.Stdout, os.Stderr))
}
