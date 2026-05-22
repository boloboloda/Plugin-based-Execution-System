package logging

import (
	"sync"
	"testing"
)

func TestDefaultLevelIsWarn(t *testing.T) {
	t.Setenv("PBES_LOG_LEVEL", "")
	once = sync.Once{}
	logger = nil

	log := Get()
	if log.Enabled(LevelInfo) {
		t.Fatal("INFO should be disabled by default")
	}
	if !log.Enabled(LevelWarn) {
		t.Fatal("WARN should be enabled by default")
	}
}
