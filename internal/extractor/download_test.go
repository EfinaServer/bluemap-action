package extractor

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func archive(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		data := "data"
		if strings.HasPrefix(name, "empty/") || strings.HasSuffix(name, "/") {
			data = ""
		}
		check(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0777, Size: int64(len(data))}))
		_, err := io.WriteString(tw, data)
		check(t, err)
	}
	check(t, tw.Close())
	check(t, gz.Close())
	return b.Bytes()
}

func TestChunkIntegrity(t *testing.T) {
	for _, tc := range []struct{ name, cr, data string }{
		{"ok", "bytes 0-3/8", "abcd"},
		{"short", "bytes 0-3/8", "ab"},
		{"long", "bytes 0-3/8", "abcdef"},
		{"shifted", "bytes 4-7/8", "efgh"},
		{"wrong start", "bytes 1-3/8", "abcd"},
		{"wrong end", "bytes 0-4/8", "abcd"},
		{"wrong total", "bytes 0-3/9", "abcd"},
		{"missing", "", "abcd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Range", tc.cr)
				w.WriteHeader(http.StatusPartialContent)
				w.(http.Flusher).Flush()
				io.WriteString(w, tc.data)
			}))
			defer s.Close()
			f, err := os.CreateTemp(t.TempDir(), "file")
			check(t, err)
			var n atomic.Int64
			err = downloadChunk(t.Context(), s.Client(), s.URL, f, 0, 3, 8, &n)
			check(t, f.Close())
			if (err == nil) != (tc.name == "ok") {
				t.Fatalf("error = %v", err)
			}
			if n.Load() > 4 {
				t.Errorf("wrote into next chunk: %d", n.Load())
			}
		})
	}
}

func TestArchiveIntegrity(t *testing.T) {
	for _, mode := range []string{"single", "parallel", "auto"} {
		for _, kind := range []string{"valid", "bad CRC", "missing trailer", "half"} {
			t.Run(mode+"/"+kind, func(t *testing.T) {
				data := archive(t, "world/level.dat")
				switch kind {
				case "bad CRC":
					data[len(data)-8] ^= 1
				case "missing trailer":
					data = data[:len(data)-8]
				case "half":
					data = data[:len(data)/2]
				}
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Accept-Encoding") != "identity" {
						t.Error("expected identity encoding")
					}
					http.ServeContent(w, r, "backup.tar.gz", time.Time{}, bytes.NewReader(data))
				}))
				defer s.Close()
				dir := t.TempDir()
				_, err := DownloadAndExtractWorlds(t.Context(), s.URL, dir, []string{"world"}, DownloadOptions{Mode: mode, Connections: 2})
				if (err == nil) != (kind == "valid") {
					t.Fatalf("error = %v", err)
				}
				tmp, err := filepath.Glob(filepath.Join(dir, ".backup-*"))
				check(t, err)
				if len(tmp) > 0 {
					t.Errorf("temp files left: %v", tmp)
				}
			})
		}
	}
}

func TestParallelCancellation(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "bytes=0-0":
			w.Header().Set("Content-Range", "bytes 0-0/100")
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte{0})
		case "bytes=0-49":
			close(started)
			select {
			case <-r.Context().Done():
				close(canceled)
			case <-time.After(4 * time.Second):
				t.Error("request was not canceled")
			}
		case "bytes=50-99":
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Error("first request did not start")
			}
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			t.Error("unexpected range")
		}
	}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := DownloadAndExtractWorlds(ctx, s.URL, t.TempDir(), []string{"world"}, DownloadOptions{Mode: "parallel", Connections: 2})
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("lost root cause: %v %v", err, ctx.Err())
	}
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("expected cancellation")
	}
}

func TestProbeErrors(t *testing.T) {
	for _, code := range []int{403, 503, 206} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "invalid/123")
			w.WriteHeader(code)
		}))
		_, _, err := probeDownload(t.Context(), s.URL)
		s.Close()
		if err == nil || code != 206 && !strings.Contains(err.Error(), fmt.Sprint(code)) {
			t.Errorf("status %d: %v", code, err)
		}
	}
	for _, url := range []string{"http://user-secret:password@%zz/?query-secret", "bogus://user-secret:password@host/?query-secret"} {
		_, _, err := probeDownload(t.Context(), url)
		if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "password") {
			t.Errorf("unsafe request error: %v", err)
		}
	}
}

func TestFailedProbeFallback(t *testing.T) {
	data := archive(t, "world/level.dat")
	for _, tc := range []struct {
		code     int
		rangeVal string
		fallback bool
		reason   string
	}{
		{416, "", true, "416"},
		{503, "", true, "503"},
		{206, "bytes 0-0/*", true, "total length"},
		{206, "malformed", true, "invalid Content-Range"},
		{401, "", false, "401"},
		{403, "", false, "403"},
		{404, "", false, "404"},
	} {
		for _, mode := range []string{"auto", "parallel"} {
			t.Run(fmt.Sprintf("%d/%s/%s", tc.code, tc.rangeVal, mode), func(t *testing.T) {
				var streamed atomic.Int32
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Range") == "" {
						streamed.Add(1)
						w.Write(data)
						return
					}
					w.Header().Set("Content-Range", tc.rangeVal)
					w.WriteHeader(tc.code)
					if tc.code == 206 {
						w.Write(data[:1])
					}
				}))
				defer s.Close()
				got, err := DownloadAndExtractWorlds(t.Context(), s.URL, t.TempDir(), []string{"world"}, DownloadOptions{Mode: mode})
				if mode == "auto" && tc.fallback {
					if err != nil || streamed.Load() != 1 || len(got.Worlds) != 1 {
						t.Fatalf("expected single download after failed probe: %+v, %v, requests=%d", got, err, streamed.Load())
					}
					if b, err := os.ReadFile(filepath.Join(got.Worlds[0].Dir, "level.dat")); err != nil || string(b) != "data" {
						t.Fatalf("extracted level.dat: %q, %v", b, err)
					}
				} else if err == nil || !strings.Contains(err.Error(), tc.reason) || streamed.Load() != 0 {
					t.Fatalf("expected probe error without fallback: %v, requests=%d", err, streamed.Load())
				}
			})
		}
	}
}

func TestProbeCancellationDoesNotFallBack(t *testing.T) {
	for _, want := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(want.Error(), func(t *testing.T) {
			var streamed atomic.Int32
			started := make(chan struct{})
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") == "" {
					streamed.Add(1)
					w.WriteHeader(500)
					return
				}
				close(started)
				<-r.Context().Done()
			}))
			defer s.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			dir := t.TempDir()
			done := make(chan error, 1)
			go func() {
				_, err := DownloadAndExtractWorlds(ctx, s.URL, dir, []string{"world"}, DownloadOptions{Mode: "auto"})
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("probe never started")
			}
			if want == context.Canceled {
				cancel()
			}
			if err := <-done; !errors.Is(err, want) || streamed.Load() != 0 {
				t.Fatalf("expected %v without fallback: %v, requests=%d", want, err, streamed.Load())
			}
		})
	}
}

func TestStreamLimit(t *testing.T) {
	data := archive(t, "world/level.dat")
	for _, limit := range []int{len(data), len(data) - 1} {
		result := Result{Worlds: []WorldResult{{Name: "world", Dir: filepath.Join(t.TempDir(), "world")}}}
		err := extractStream(t.Context(), bytes.NewReader(data), &result, int64(limit))
		if limit == len(data) {
			check(t, err)
		} else if err == nil || !strings.Contains(err.Error(), "compressed") {
			t.Fatalf("missing size error: %v", err)
		}
	}
}
