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

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

const maxLine = 64 << 10

var (
	ansi          = regexp.MustCompile(`\x1b\[[0-9;:]*m`)
	startUpdating = regexp.MustCompile(`^Start updating ([0-9]+) maps\b`)
	noRegions     = regexp.MustCompile(`^No regions found in world '(.+)#([^']+)', update-task for map '(\w+)'`)
)

// os/exec drains the two streams concurrently. Each has its own partial
// line, but the load count and diagnostics belong to the whole render.
type monitor struct {
	mu         sync.Mutex
	input      mapcheck.Input
	maps       map[string]mapcheck.Map
	cancel     context.CancelFunc
	static     int
	expected   int
	recognized bool
	details    bytes.Buffer
	warnings   []string
	failure    string
}

func newMonitor(opts RenderOptions, cancel context.CancelFunc) *monitor {
	m := &monitor{input: opts.Input, cancel: cancel, maps: make(map[string]mapcheck.Map)}
	for _, checked := range opts.Maps {
		m.maps[checked.ID] = checked
		if !checked.MissingRoot {
			m.expected++
		}
	}
	return m
}

type logStream struct {
	m                 *monitor
	dst               io.Writer
	line              []byte
	overflow, warning bool
}

func (m *monitor) stream(dst io.Writer) *logStream { return &logStream{m: m, dst: dst} }

func (s *logStream) Write(p []byte) (int, error) {
	n, err := s.dst.Write(p)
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
	return n, err
}

func (s *logStream) flush() {
	if !s.overflow && len(s.line) > 0 {
		line := strings.TrimSpace(ansi.ReplaceAllString(string(s.line), ""))
		msg := line
		if strings.HasPrefix(line, "[") {
			if prefix, rest, ok := strings.Cut(line, "]"); ok {
				s.warning = strings.HasSuffix(prefix, " WARNING") || strings.HasSuffix(prefix, " WARN") || strings.HasSuffix(prefix, " ERROR")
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
	if warning && line != "" {
		m.details.WriteByte('\n')
		m.details.WriteString(line)
		if excess := m.details.Len() - maxLine; excess > 0 {
			m.details.Next(excess)
			// Keep complete lines, including the newline before the first one.
			if i := bytes.IndexByte(m.details.Bytes(), '\n'); i > 0 {
				m.details.Next(i)
			}
		}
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
		match := noRegions.FindStringSubmatch(msg)
		if match == nil {
			return
		}
		checked, ok := m.maps[match[3]]
		if !ok {
			return
		}
		delete(m.maps, checked.ID)
		broken, message := checked.ExplainEmpty(m.input, match[1], match[2])
		if broken {
			m.failure = message
			m.cancel()
		} else if message != "" {
			m.warnings = append(m.warnings, message)
		}
	}
}

func (m *monitor) result(ctxErr, runErr error) ([]string, error) {
	if m.failure != "" {
		return m.warnings, errors.New(m.failure + m.details.String())
	}
	if ctxErr != nil {
		return m.warnings, ctxErr
	}
	if runErr != nil {
		return m.warnings, fmt.Errorf("BlueMap render failed: %w%s", runErr, m.details.String())
	}
	if !m.recognized {
		m.warnings = append(m.warnings, "Unrecognized BlueMap output: could not verify the number of maps loaded")
	}
	return m.warnings, nil
}
