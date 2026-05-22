package main

import (
	"time"

	"github.com/1scream/pbes-go/pkg/pluginapi"
)

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "slow",
		Version:     "1.0.0",
		Description: "Sleeps for data['sleep'] seconds (default 10). Demonstrates host timeout / SIGKILL.",
	}, run)
}

func run(data map[string]any) (map[string]any, error) {
	// JSON numbers always decode to float64 in map[string]any.
	sleep := 10.0
	if v, ok := data["sleep"].(float64); ok {
		sleep = v
	}
	time.Sleep(time.Duration(sleep * float64(time.Second)))
	return map[string]any{"slept_seconds": sleep}, nil
}
