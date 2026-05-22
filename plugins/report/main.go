package main

import (
	"strconv"
	"strings"

	"github.com/1scream/pbes-go/pkg/pluginapi"
)

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "report",
		Version:     "1.0.0",
		Description: "Generates a tiny markdown report. Depends on word-counter for word totals.",
		Dependencies: []pluginapi.Dependency{
			{Name: "word-counter", Version: ">=1.0.0"},
		},
	}, run)
}

func run(data map[string]any) (map[string]any, error) {
	text, _ := data["text"].(string)
	words := len(strings.Fields(text))
	body := "## Report\n\n" +
		"- words: " + strconv.Itoa(words) + "\n" +
		"- chars: " + strconv.Itoa(len(text)) + "\n"
	return map[string]any{"markdown": body}, nil
}
