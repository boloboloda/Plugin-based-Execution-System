package main

import (
	"strings"

	"github.com/1scream/pbes-go/pkg/pluginapi"
)

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "word-counter",
		Version:     "1.0.0",
		Description: "Counts words, lines, chars in data['text']. Demonstrates business errors.",
	}, run)
}

func run(data map[string]any) (map[string]any, error) {
	raw, present := data["text"]
	if !present {
		return nil, &pluginapi.BusinessError{
			Type:    "ValidationError",
			Message: "missing required field 'text'",
		}
	}
	text, ok := raw.(string)
	if !ok {
		return nil, &pluginapi.BusinessError{
			Type:    "ValidationError",
			Message: "field 'text' must be a string",
		}
	}
	return map[string]any{
		"words": len(strings.Fields(text)),
		"lines": lineCount(text),
		"chars": len(text),
	}, nil
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}
