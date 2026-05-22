// Package watcher polls a directory for change events.
package watcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// EventOp distinguishes added / modified / removed files.
type EventOp int

const (
	OpAdded EventOp = iota
	OpModified
	OpRemoved
)

func (o EventOp) String() string {
	switch o {
	case OpAdded:
		return "ADDED"
	case OpModified:
		return "MODIFIED"
	case OpRemoved:
		return "REMOVED"
	default:
		return "UNKNOWN"
	}
}

// Event describes a single observed change.
type Event struct {
	Path string
	Op   EventOp
}

type fileSig struct {
	mtime time.Time
	size  int64
}

// Watcher polls dir at the configured interval.
type Watcher struct {
	dir      string
	interval time.Duration
	events   chan Event
	errs     chan error
	stop     chan struct{}
	done     chan struct{}
	once     sync.Once
}

// New starts the polling goroutine immediately. Existing files establish the
// baseline and do not emit an initial event burst.
func New(dir string, interval time.Duration) (*Watcher, error) {
	if interval <= 0 {
		return nil, errors.New("interval must be positive")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("watcher: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("watcher: %s is not a directory", dir)
	}
	w := &Watcher{
		dir:      dir,
		interval: interval,
		events:   make(chan Event, 32),
		errs:     make(chan error, 4),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	initial, err := w.scan()
	if err != nil {
		return nil, err
	}
	go w.loop(initial)
	return w, nil
}

func (w *Watcher) Events() <-chan Event { return w.events }
func (w *Watcher) Errors() <-chan error { return w.errs }

// Close stops the polling loop. It is safe to call more than once.
func (w *Watcher) Close() error {
	w.once.Do(func() { close(w.stop) })
	<-w.done
	return nil
}

func (w *Watcher) loop(prev map[string]fileSig) {
	ticker := time.NewTicker(w.interval)
	defer func() {
		ticker.Stop()
		close(w.events)
		close(w.errs)
		close(w.done)
	}()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			next, err := w.scan()
			if err != nil {
				select {
				case w.errs <- err:
				default:
				}
				continue
			}
			w.emit(prev, next)
			prev = next
		}
	}
}

func (w *Watcher) scan() (map[string]fileSig, error) {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string]fileSig, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "" || name[0] == '.' {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out[filepath.Join(w.dir, name)] = fileSig{
			mtime: info.ModTime(),
			size:  info.Size(),
		}
	}
	return out, nil
}

func (w *Watcher) emit(prev, next map[string]fileSig) {
	for path, sig := range next {
		old, existed := prev[path]
		switch {
		case !existed:
			w.send(Event{Path: path, Op: OpAdded})
		case old.mtime != sig.mtime || old.size != sig.size:
			w.send(Event{Path: path, Op: OpModified})
		}
	}
	for path := range prev {
		if _, ok := next[path]; !ok {
			w.send(Event{Path: path, Op: OpRemoved})
		}
	}
}

func (w *Watcher) send(ev Event) {
	select {
	case w.events <- ev:
	default:
	}
}
