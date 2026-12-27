package bluemap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

func TestRenderArgs(t *testing.T) {
	for _, tc := range []struct {
		force bool
		ids   []string
		want  string
	}{
		{false, nil, "-v 26.4 -r"},
		{false, []string{"ignored"}, "-v 26.4 -r"},
		{true, nil, "-v 26.4 -r -f"},
		{true, []string{"a", "b"}, "-v 26.4 -r -f -m a,b"},
	} {
		if got := renderArgs("26.4", tc.force, tc.ids); !slices.Equal(got, strings.Fields(tc.want)) {
			t.Errorf("args: %q", got)
		}
	}
}

func TestRenderOutput(t *testing.T) {
	const static = "[17:14:42 INFO] The map 'Static' has no world configured. The map will be displayed, but it will not be updated by this bluemap instance!\r\n"
	const start = "[17:14:42 INFO] \x1b[32mStart updating 1 maps ...\x1b[0m"
	const missing = "[17:14:42 WARNING] \n################################\n '/missing' does not exist or is no directory!\n Check the world setting\n################################\n"
	for _, tc := range []struct {
		name, log  string
		count      int
		fail, warn bool
	}{
		{"ok", static + start, 2, false, false},
		{"failure", missing + static + "[17:14:42 INFO] Loading map 'other'...\n" + start + "\n", 3, true, false},
		{"negative", static + start, 1, false, true},
		{"unknown", "updating all maps\n", 1, false, true},
		{"long", strings.Repeat("a", 512<<10) + start + "\n" + start, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m := newMonitor(RenderOptions{Maps: make([]mapcheck.Map, tc.count)}, cancel)
			var dst bytes.Buffer
			w := m.stream(&dst)
			for i := 0; i < len(tc.log); i += 1234 {
				chunk := tc.log[i:min(i+1234, len(tc.log))]
				if n, err := io.WriteString(w, chunk); n != len(chunk) || err != nil {
					t.Fatal(n, err)
				}
			}
			w.finish()
			warnings, err := m.result()
			if dst.String() != tc.log || (ctx.Err() != nil) != tc.fail || (err != nil) != tc.fail || (len(warnings) > 0) != tc.warn {
				t.Fatalf("output matches=%v cancelled=%v err=%v warnings=%v", dst.String() == tc.log, ctx.Err(), err, warnings)
			}
			if tc.fail && (!strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), "1 map") || strings.Contains(err.Error(), "\x1b")) {
				t.Fatal(err)
			}
		})
	}
}

func TestNoRegions(t *testing.T) {
	for _, tc := range []struct {
		status       mapcheck.Status
		broken, warn bool
	}{
		{mapcheck.Empty, false, false}, {mapcheck.Unknown, false, false}, {mapcheck.Renderable, false, true}, {mapcheck.Renderable, true, false},
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "config/maps"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config/maps/end.conf"), []byte("world: \"world\"\ndimension: \"minecraft:the_end\""), 0644); err != nil {
			t.Fatal(err)
		}
		o := RenderOptions{Input: mapcheck.Input{ServerDir: dir, WorldName: "world"}, Maps: []mapcheck.Map{{ID: "end", Status: tc.status}}}
		if tc.broken {
			o.Input.RegionDirs = []mapcheck.RegionDir{{Path: "world_the_end/DIM1"}}
		}
		ctx, cancel := context.WithCancel(t.Context())
		m := newMonitor(o, cancel)
		w := m.stream(io.Discard)
		io.WriteString(w, "[12:00:00 INFO] Start updating 1 maps ...\n")
		for range 2 {
			io.WriteString(w, "[12:00:01 WARNING] No regions found in world 'world#minecraft:the_end', update-task for map 'end' will not be created.\n")
		}
		w.finish()
		warnings, err := m.result()
		if (err != nil) != tc.broken || (ctx.Err() != nil) != tc.broken || (len(warnings) == 1) != tc.warn || len(warnings) > 1 {
			t.Errorf("%+v: %v, %v", tc, err, warnings)
		}
		cancel()
	}
}

func TestInterruptRender(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	for _, external := range []bool{false, true} {
		dir := t.TempDir()
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		script := "#!/bin/sh\ntrap 'echo saved > saved; exit 1' INT\necho ready > ready\n"
		if !external {
			script += "echo '[12:00:00 WARNING] missing world' >&2\necho '[12:00:00 INFO] Start updating 0 maps ...' >&2\n"
		}
		script += "while true; do sleep 0.05; done\n"
		if err := os.WriteFile(filepath.Join(dir, "java"), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		if external {
			go func() {
				for ctx.Err() == nil {
					if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
						cancel()
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
		}
		_, _, err := Render(ctx, "test.jar", RenderOptions{Input: mapcheck.Input{ServerDir: dir}, Maps: []mapcheck.Map{{ID: "test"}}})
		cancel()
		if external && !errors.Is(err, context.Canceled) || !external && (err == nil || !strings.Contains(err.Error(), "missing world")) {
			t.Errorf("external=%v: %v", external, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "saved")); err != nil {
			t.Error(err)
		}
	}
}

func TestMissingRootExcludedFromExpectedMaps(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := newMonitor(RenderOptions{Maps: []mapcheck.Map{{ID: "overworld"}, {ID: "nether", Status: mapcheck.Empty, MissingRoot: true}}}, cancel)
	w := m.stream(io.Discard)
	io.WriteString(w, "[12:00:01 INFO] Start updating 1 maps ...\n")
	w.finish()
	if warnings, err := m.result(); err != nil || len(warnings) != 0 || ctx.Err() != nil {
		t.Fatalf("%v, %v", err, warnings)
	}
}

func TestMonitorDrainsWithStalledOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := newMonitor(RenderOptions{Maps: []mapcheck.Map{{ID: "missing"}}}, cancel)
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	out, stderr := m.stream(writer), m.stream(io.Discard)
	done := make(chan struct{})
	go func() {
		defer close(done)
		block := bytes.Repeat([]byte("x"), 32<<10)
		for range 300 {
			out.Write(block)
		}
		io.WriteString(out, "\n[17:14:42 INFO] Start up")
		io.WriteString(stderr, "[17:14:42 WARNING] could not load world\n")
		io.WriteString(out, "dating 0 maps ...\n")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stalled terminal blocked the monitor")
	}
	reader.Close()
	out.finish()
	stderr.finish()
	warnings, err := m.result()
	if ctx.Err() == nil || len(warnings) != 1 || err == nil || !strings.Contains(err.Error(), "could not load world") {
		t.Fatalf("cancelled=%v err=%v warnings=%v", ctx.Err(), err, warnings)
	}
}
