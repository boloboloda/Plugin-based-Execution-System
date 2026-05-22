package main

import "github.com/1scream/pbes-go/pkg/pluginapi"

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "crash",
		Version:     "1.0.0",
		Description: "Always panics. Verifies process-level isolation in the host runner.",
	}, run)
}

func run(_ map[string]any) (map[string]any, error) {
	panic("intentional crash for isolation demo")
}
