package bluemap

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestEnsureCLI(t *testing.T) {
	const good = "verified CLI"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(good)))
	for _, tc := range []struct {
		name, cache, body, digest string
		calls                     int32
		fail                      bool
	}{
		{"cached", good, "", digest, 0, false},
		{"one byte cache", "x", good, digest, 1, false},
		{"bad cache and download", "x", "wrong", digest, 1, true},
		{"bad download", "", "wrong", digest, 1, true},
		{"empty download", "", "", "", 1, true},
		{"no digest", "", good, "", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cache := filepath.Join(dir, CLIJarName("5.1"))
			if tc.cache != "" {
				if err := os.WriteFile(cache, []byte(tc.cache), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var calls atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/v5.1/BlueMap-5.1-cli.jar" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Errorf("unexpected request: %v", r)
				}
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			got, err := ensureCLI(t.Context(), dir, Artifact{"5.1", "BlueMap-5.1-cli.jar", tc.digest}, s.URL)
			if (err != nil) != tc.fail || calls.Load() != tc.calls {
				t.Fatalf("got %d requests, error %v", calls.Load(), err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if tc.fail {
				if len(entries) != 0 {
					t.Errorf("unexpected files: %v", entries)
				}
				return
			}
			data, err := os.ReadFile(got)
			if err != nil || string(data) != good || got != cache || len(entries) != 1 {
				t.Errorf("result: %q, %q, %v, %v", got, data, entries, err)
			}
		})
	}
}
