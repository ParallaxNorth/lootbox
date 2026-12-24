package main

import (
	"os"

	"github.com/ParallaxNorth/lootbox/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
