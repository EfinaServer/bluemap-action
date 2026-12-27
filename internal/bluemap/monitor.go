package bluemap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

const maxLine = 64 << 10

var (
	ansi          = regexp.MustCompile(`\x1b\[[0-9;:]*m`)
	startUpdating = regexp.MustCompile(`^Start updating ([0-9]+) maps\b`)
	noRegions     = regexp.MustCompile(`^No regions found in world .+, update-task for map '(\w+)'`)
)

// os/exec drains the two streams concurrently. Each has its own partial
// line, but the load count and diagnostics belong to the whole render.
type monitor struct {
	mu         sync.Mutex
	opts       RenderOptions
	cancel     context.CancelFunc
	static     int
	expected   int
	recognized bool
	seen       map[string]bool
	empty      chan mapcheck.Map
	checked    chan emptyResult
	details    strings.Builder
	warnings   []string
	failure    string
}

func newMonitor(opts RenderOptions, cancel context.CancelFunc) *monitor {
	m := &monitor{opts: opts, cancel: cancel, seen: make(map[string]bool),
		empty: make(chan mapcheck.Map, len(opts.Maps)), checked: make(chan emptyResult, 1)}
	for _, checked := range opts.Maps {
		if !checked.MissingRoot {
			m.expected++
		}
	}
	go m.checkEmpty()
	return m
}

type logStream struct {
	m                 *monitor
	line              []byte
	overflow, warning bool
	outputMu          sync.Mutex
	pending           []byte
	ready             chan struct{}
	done              chan error
	dropped           bool
}

// Drain Java even if a terminal stops reading. Bound the backlog by bytes,
// so bursts of short writes don't overflow a queue of individual lines.
func (m *monitor) stream(dst io.Writer) *logStream {
	s := &logStream{m: m, ready: make(chan struct{}, 1), done: make(chan error, 1)}
	go func() {
		for range s.ready {
			s.outputMu.Lock()
			chunk := s.pending
			s.pending = nil
			s.outputMu.Unlock()
			if _, err := dst.Write(chunk); err != nil {
				s.done <- err
				return
			}
		}
		s.done <- nil
	}()
	return s
}

func (s *logStream) Write(p []byte) (int, error) {
	n := len(p)
	s.outputMu.Lock()
	if len(s.pending)+n > 4<<20 {
		s.dropped = true
	} else {
		s.pending = append(s.pending, p...)
		select {
		case s.ready <- struct{}{}:
		default:
		}
	}
	s.outputMu.Unlock()
	for len(p) > 0 {
		i := bytes.IndexAny(p, "\r\n")
		if i < 0 {
			i = len(p)
		}
		if len(s.line)+i > maxLine {
			s.overflow = true
		}
		if !s.overflow {
			s.line = append(s.line, p[:i]...)
		}
		if i == len(p) {
			break
		}
		s.flush()
		p = p[i+1:]
	}
	return n, nil
}

func (s *logStream) finish() {
	s.flush()
	close(s.ready)
	select {
	case err := <-s.done:
		s.dropped = s.dropped || err != nil
	case <-time.After(time.Second):
		s.dropped = true
	}
	if s.dropped {
		s.m.warnings = append(s.m.warnings, "Could not forward all BlueMap output to the terminal")
	}
}

func (s *logStream) flush() {
	if !s.overflow && len(s.line) > 0 {
		line := strings.TrimSpace(ansi.ReplaceAllString(string(s.line), ""))
		msg := line
		if strings.HasPrefix(line, "[") {
			if prefix, rest, ok := strings.Cut(line, "]"); ok {
				s.warning = strings.HasSuffix(prefix, " WARNING") || strings.HasSuffix(prefix, " WARN")
				msg = strings.TrimSpace(rest)
			}
		}
		s.m.observe(msg, line, s.warning)
	}
	s.overflow = false
	s.line = s.line[:0]
}

func (m *monitor) observe(msg, line string, warning bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if warning && line != "" && m.details.Len() < maxLine {
		m.details.WriteByte('\n')
		m.details.WriteString(line)
	}
	if m.failure != "" {
		return
	}
	switch {
	case strings.HasPrefix(msg, "The map '") && strings.Contains(msg, "' has no world configured"):
		m.static++
	case strings.HasPrefix(msg, "Start updating "):
		match := startUpdating.FindStringSubmatch(msg)
		if match == nil {
			return
		}
		loaded, err := strconv.Atoi(match[1])
		if err != nil {
			return
		}
		failed := m.expected - m.static - loaded
		m.recognized = failed >= 0
		if failed > 0 {
			m.failure = fmt.Sprintf("BlueMap failed to load %d map(s) (expected: %d, static: %d, updating: %d)", failed, m.expected, m.static, loaded)
			m.cancel()
		}
	case strings.HasPrefix(msg, "No regions found in world "):
		if match := noRegions.FindStringSubmatch(msg); match != nil {
			id := match[1]
			if !m.seen[id] {
				for _, checked := range m.opts.Maps {
					if checked.ID == id {
						m.seen[id] = true
						m.empty <- checked
						break
					}
				}
			}
		}
	}
}

type emptyResult struct {
	warnings []string
	failure  string
}

// Keep filesystem reads off the pipe readers. The queue can hold one
// report for every checked map and repeated reports are filtered above.
func (m *monitor) checkEmpty() {
	var result emptyResult
	for checked := range m.empty {
		broken, message := mapcheck.ExplainEmpty(m.opts.Input, checked.ID)
		if broken {
			result.failure = message
			m.cancel()
			break
		} else if checked.Status != mapcheck.Empty && checked.Status != mapcheck.Unknown {
			result.warnings = append(result.warnings, message)
		}
	}
	m.checked <- result
}

func (m *monitor) result() ([]string, error) {
	close(m.empty)
	select {
	case result := <-m.checked:
		m.warnings = append(m.warnings, result.warnings...)
		if m.failure == "" {
			m.failure = result.failure
		}
	case <-time.After(10 * time.Second):
		m.warnings = append(m.warnings, "Timed out checking maps with no regions")
	}
	if m.failure != "" {
		return m.warnings, errors.New(m.failure + m.details.String())
	}
	if !m.recognized {
		m.warnings = append(m.warnings, "Unrecognized BlueMap output: could not verify the number of maps loaded")
	}
	return m.warnings, nil
}
