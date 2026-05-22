package util

// LimitBuffer stores only the first limit bytes written to it while reporting
// successful writes. Use it for child stdout, where truncation is a protocol
// error but memory must stay bounded.
type LimitBuffer struct {
	limit     int
	buf       []byte
	truncated bool
}

func NewLimitBuffer(limit int) *LimitBuffer {
	if limit < 0 {
		limit = 0
	}
	return &LimitBuffer{limit: limit}
}

func (b *LimitBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - len(b.buf)
	if remaining > 0 {
		if len(p) < remaining {
			remaining = len(p)
		}
		b.buf = append(b.buf, p[:remaining]...)
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

func (b *LimitBuffer) Bytes() []byte { return b.buf }

func (b *LimitBuffer) String() string { return string(b.buf) }

func (b *LimitBuffer) Truncated() bool { return b.truncated }

func (b *LimitBuffer) Limit() int { return b.limit }

// TailBuffer stores only the last limit bytes written to it. Use it for child
// stderr, where the latest failure context is the useful part.
type TailBuffer struct {
	limit     int
	buf       []byte
	truncated bool
}

func NewTailBuffer(limit int) *TailBuffer {
	if limit < 0 {
		limit = 0
	}
	return &TailBuffer{limit: limit}
}

func (b *TailBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.limit == 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) >= b.limit {
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		b.truncated = true
		return len(p), nil
	}
	if overflow := len(b.buf) + len(p) - b.limit; overflow > 0 {
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
		b.truncated = true
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *TailBuffer) String() string {
	if b.truncated {
		return "..." + string(b.buf)
	}
	return string(b.buf)
}
