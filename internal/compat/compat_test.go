package compat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func offline(t *testing.T) *Checker {
	t.Helper()
	return &Checker{BaseURL: "://unexpected-network"}
}

func TestReleaseTable(t *testing.T) {
	b, err := os.ReadFile("testdata/releases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		githubRelease
		ComputedSHA256 string `json:"computed_sha256"`
	}
	if err := json.Unmarshal(b, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) != 32 || len(releases) != len(fixtures) {
		t.Fatalf("got %d fixtures, %d releases", len(fixtures), len(releases))
	}
	c := offline(t)
	for i, f := range fixtures {
		v := fmt.Sprintf("5.%d", i)
		got, err := c.Resolve(t.Context(), v)
		if err != nil {
			t.Fatal(err)
		}
		want, err := f.parse(v, false)
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		if want.SHA256 == "" {
			want.SHA256 = f.ComputedSHA256
		}
		if len(want.SHA256) != 64 || got != want || got != releases[i] {
			t.Errorf("%s: got %+v, want %+v", v, got, want)
		}
		if err := c.Check(t.Context(), v, got.MaxMinecraft); err != nil {
			t.Error(err)
		}
	}
}

func TestCheckOffline(t *testing.T) {
	c := offline(t)
	for _, tc := range []struct {
		bm, mc       string
		want         error
		max, minimum string
	}{
		{"5.29", "26.3", nil, "", ""},
		{"5.29", "26.4", ErrUnsupported, "26.3", "5.30"},
		{"5.30", "26.4", nil, "", ""},
		{"5.30", "26.4.1", ErrUnsupported, "26.4", "5.31"},
		{"5.31", "26.4.1", nil, "", ""},
		{"5.30", "26.4-pre-1", nil, "", ""},
		{"5.31", "26.5", ErrUnsupported, "26.4.1", "unknown"},
		{"5.16", "26.1", ErrUnsupported, "1.21.11", "5.17"},
		{"4.1", "1.20.6", nil, "", ""},
		{"4.1", "1.21", ErrUnsupported, "1.20.6", "5.1"},
		{"5.32-beta.1", "26.4.1", nil, "", ""},
		{"6.0", "26.4", nil, "", ""},
		{"5.3", "1.21.10", ErrUnsupported, "1.21.1", "5.12"},
		{"5.31", "25w46a", ErrFormat, "26.4.1", "unknown"},
		{"5.3", "1..2", ErrFormat, "", ""},
		{"5..3", "1.21", ErrFormat, "", ""},
		{"5.bad", "1.21", ErrFormat, "", ""},
		{"5.3/bad", "1.21", ErrFormat, "", ""},
		{"5.3-", "1.21", ErrFormat, "", ""},
	} {
		t.Run(tc.bm+"-"+tc.mc, func(t *testing.T) {
			err := c.Check(t.Context(), tc.bm, tc.mc)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err != nil {
				checkMessage(t, err, tc.bm, tc.mc, tc.max, tc.minimum)
			}
		})
	}
}

func checkMessage(t *testing.T, err error, parts ...string) {
	t.Helper()
	parts = append(parts, "bluemap_version")
	if !errors.Is(err, ErrUnsupported) {
		parts = append(parts, "bluemap-action", `version_check = "off"`)
	}
	for _, s := range parts {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q missing %q", err, s)
		}
	}
}

func TestMinimumBlueMap(t *testing.T) {
	for mc, want := range map[string]string{
		"1.20.6": "5.0", "1.21.11": "5.14", "26.1.0": "5.17", "26.1.2": "5.20",
		"26.4 Pre-Release 1": "5.30", "26.4.1": "5.31", "26.5": "", "25w46a": "", "26.4x": "",
	} {
		if got, ok := MinimumBlueMap(mc); got != want || ok != (want != "") {
			t.Errorf("%q: got %q, %t, want %q", mc, got, ok, want)
		}
	}
}

const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const response = `{"tag_name":"v5.32-beta.1","body":"bluemap-5.32-beta.1-paper.jar | Minecraft 1.13.2 - 27.0\r\nbluemap-5.32-beta.1-cli.jar | Minecraft 1.13.2 - 26.5\r\n","assets":[{"name":"bluemap-5.32-beta.1-cli.jar","digest":"sha256:` + digest + `"}]}`

func TestCache(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/repos/BlueMap-Minecraft/BlueMap/releases/tags/v5.32-beta.1" || r.Header.Get("Authorization") != "Bearer example" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, response)
	}))
	defer server.Close()
	c := Checker{Client: server.Client(), BaseURL: server.URL + "/", Token: "example"}
	const v = "5.32-beta.1"
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := c.Check(t.Context(), v, "26.5"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := c.Resolve(t.Context(), v)
	if err != nil || got != (Release{v, "bluemap-" + v + "-cli.jar", digest, "26.5"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := c.Check(t.Context(), v, "26.5.1"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("got %v", err)
	} else {
		checkMessage(t, err, v, "26.5.1", "26.5", "unknown")
	}
	if calls.Load() != 1 {
		t.Errorf("got %d API calls", calls.Load())
	}
}

func TestNoDigest(t *testing.T) {
	for _, v := range []string{"4.1", "5.32-beta.1"} {
		t.Run(v, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if v == "4.1" {
					fmt.Fprint(w, `{"tag_name":"v4.1","assets":[{"name":"BlueMap-4.1-cli.jar"}]}`)
					return
				}
				fmt.Fprint(w, strings.Replace(response, `"sha256:`+digest+`"`, "null", 1))
			}))
			defer server.Close()
			c := Checker{BaseURL: server.URL}
			got, err := c.Resolve(t.Context(), v)
			if err != nil || got.SHA256 != "" || got.AssetName == "" {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestAPIError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"rate limit", 429, "secret", ErrUnavailable},
		{"forbidden", 403, "secret", ErrUnavailable},
		{"server", 503, "secret", ErrUnavailable},
		{"bad JSON", 200, "secret", ErrFormat},
		{"long response", 200, strings.Repeat(" ", 2<<20) + response, ErrFormat},
		{"wrong tag", 200, strings.Replace(response, "v5.32", "v5.33", 1), ErrFormat},
		{"no CLI", 200, strings.Replace(response, "-cli.jar", "-forge.jar", 1), ErrFormat},
		{"wrong version", 200, strings.Replace(response, "5.32-beta.1-cli", "5.32-beta.2-cli", 1), ErrFormat},
		{"duplicate", 200, strings.Replace(response, `\r\n"`, `\r\nbluemap-5.32-beta.1-cli.jar | Minecraft 1.13.2 - 26.4"`, 1), ErrFormat},
		{"bad lower", 200, strings.ReplaceAll(response, "1.13.2", "1..2"), ErrFormat},
		{"backwards", 200, strings.ReplaceAll(response, "1.13.2", "27.2"), ErrFormat},
		{"bad upper", 200, strings.Replace(response, "26.5", "26.5.1extra", 1), ErrFormat},
		{"bad digest", 200, strings.Replace(response, digest, "abc", 1), ErrFormat},
		{"wrong asset", 200, strings.Replace(response, `"name":"bluemap`, `"name":"other`, 1), ErrFormat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }))
			defer server.Close()
			c := Checker{BaseURL: server.URL}
			err := c.Check(t.Context(), "5.32-beta.1", "26.5")
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			checkMessage(t, err, "5.32-beta.1", "26.5", "26.4.1", "unknown")
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := Checker{BaseURL: "http://127.0.0.1:1"}
	if err := c.Check(ctx, "6.0", "27.1"); !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

// A caller that explicitly disables version checks still needs to verify the jar.
func TestMalformedNotesKeepAsset(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Replace(response, "26.5", "future", 1))
	}))
	defer server.Close()
	c := Checker{BaseURL: server.URL}
	got, err := c.Resolve(t.Context(), "5.32-beta.1")
	if !errors.Is(err, ErrFormat) || got.MaxMinecraft != "" || got.SHA256 != digest || got.AssetName != "bluemap-5.32-beta.1-cli.jar" {
		t.Fatalf("got %+v, %v", got, err)
	}
}
