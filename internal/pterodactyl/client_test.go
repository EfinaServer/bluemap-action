package pterodactyl

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLatestBackup(t *testing.T) {
	for _, tc := range []struct{ name, second, want string }{
		{"single", "", "old"},
		{"newer second page", `"current_page":2,"total_pages":2`, "latest"},
		{"repeated page", `"current_page":1,"total_pages":2`, ""},
		{"growing page count", `"current_page":2,"total_pages":3`, ""},
		{"failed page", "error", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 2 {
					http.Error(w, "loop", http.StatusInternalServerError)
					return
				}
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("missing API key")
				}
				if r.URL.Query().Get("page") == "2" {
					if tc.second == "error" {
						http.Error(w, "error", http.StatusServiceUnavailable)
						return
					}
					fmt.Fprintf(w, `{"data":[{"attributes":{"uuid":"failed","is_successful":false,"created_at":"2026-01-03T00:00:00Z"}},{"attributes":{"uuid":"latest","is_successful":true,"created_at":"2026-01-02T00:00:00Z"}}],"meta":{"pagination":{%s}}}`, tc.second)
					return
				}
				meta := ""
				if tc.second != "" {
					meta = `,"meta":{"pagination":{"current_page":1,"total_pages":2}}`
				}
				fmt.Fprintf(w, `{"data":[{"attributes":{"uuid":"old","is_successful":true,"created_at":"2026-01-01T00:00:00Z"}}]%s}`, meta)
			}))
			defer server.Close()
			got, err := NewClient(server.URL, "test-key").GetLatestBackup(t.Context(), "demo")
			if tc.want == "" {
				if err == nil {
					t.Fatalf("expected pagination error, got %+v", got)
				}
			} else if err != nil || got.UUID != tc.want {
				t.Errorf("got %+v, %v, want %s", got, err, tc.want)
			}
			if calls.Load() > 2 {
				t.Fatal("requested too many pages")
			}
		})
	}
}

func TestPanelError(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied test-key https://user-secret:password@host/?secret-token="+strings.Repeat("x", 2048), http.StatusForbidden)
	}))
	defer s.Close()
	_, err := NewClient(s.URL, "test-key").GetLatestBackup(t.Context(), "demo")
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "test-key") || strings.Contains(err.Error(), "user-secret") || strings.Contains(err.Error(), "secret-token") || len(err.Error()) > 600 {
		t.Errorf("unsafe panel error: %v", err)
	}
}

func TestPanelTruncatesLongErrors(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied "+strings.Repeat("x", 2048), http.StatusForbidden)
	}))
	defer s.Close()
	_, err := NewClient(s.URL, "key").GetLatestBackup(t.Context(), "demo")
	if err == nil || !strings.Contains(err.Error(), "denied") || len(err.Error()) > 600 {
		t.Errorf("expected a short diagnostic: %v", err)
	}
}
