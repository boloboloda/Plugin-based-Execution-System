package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/1scream/pbes-go/internal/registry"
	"github.com/1scream/pbes-go/internal/watcher"
)

const defaultShellPollInterval = 500 * time.Millisecond

func runShell(
	reg *registry.Registry,
	g globals,
	in io.Reader,
	stdout, stderr io.Writer,
	watcherDisabled bool,
) int {
	interrupts, stopInterrupts := shellInterrupts(in)
	defer stopInterrupts()
	return runShellWithInterrupts(reg, g, in, stdout, stderr, watcherDisabled, interrupts)
}

func runShellWithInterrupts(
	reg *registry.Registry,
	g globals,
	in io.Reader,
	stdout, stderr io.Writer,
	watcherDisabled bool,
	interrupts <-chan os.Signal,
) int {
	var w *watcher.Watcher
	if !watcherDisabled {
		if ww, err := watcher.New(g.pluginDir, shellPollInterval()); err == nil {
			w = ww
			go func() {
				events := w.Events()
				errs := w.Errors()
				for events != nil || errs != nil {
					select {
					case _, ok := <-events:
						if !ok {
							events = nil
							continue
						}
						if err := reg.Reload(context.Background()); err != nil {
							fmt.Fprintf(stderr, "[auto] reload failed: %v\n", err)
							continue
						}
						fmt.Fprintln(stderr, "[auto] plugins/bin/ changed - reloaded")
					case err, ok := <-errs:
						if !ok {
							errs = nil
							continue
						}
						fmt.Fprintf(stderr, "[auto] watcher error: %v\n", err)
					}
				}
			}()
			defer w.Close()
		}
	}

	fmt.Fprintln(stdout, "pbes shell - type 'help' or 'exit'")
	lines := scanShellLines(in)
	for {
		fmt.Fprint(stdout, "pbes> ")
		select {
		case <-interrupts:
			fmt.Fprintln(stdout)
			return 0
		case line, ok := <-lines:
			if !ok {
				return 0
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if line == "exit" || line == "quit" {
				return 0
			}
			parts := tokenize(line)
			if len(parts) == 0 {
				continue
			}
			_ = dispatch(reg, g, parts[0], parts[1:], stdout, stderr)
		}
	}
}

func shellInterrupts(in io.Reader) (<-chan os.Signal, func()) {
	f, ok := in.(*os.File)
	if !ok || f != os.Stdin {
		return nil, func() {}
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	return ch, func() { signal.Stop(ch) }
}

func scanShellLines(in io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(in)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	return lines
}

func shellPollInterval() time.Duration {
	raw := os.Getenv("PBES_RELOAD_POLL_INTERVAL")
	if raw == "" {
		return defaultShellPollInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return defaultShellPollInterval
	}
	return d
}

func tokenize(line string) []string {
	var out []string
	var cur strings.Builder
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		case '\'', '"':
			quote = c
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
