package main

import "github.com/1scream/pbes-go/pkg/pluginapi"

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "hello",
		Version:     "1.0.0",
		Description: "Greets data['name']; the canonical hello-world plugin.",
	}, run)
}

func run(data map[string]any) (map[string]any, error) {
	target, _ := data["name"].(string)
	if target == "" {
		target = "world"
	}
	return map[string]any{"message": "hello, " + target + "!"}, nil
}
