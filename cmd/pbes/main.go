package main

import (
	"os"

	"github.com/1scream/pbes-go/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
