package bluemap

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

func TestChildEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"PTERODACTYL_API_KEY", "PTERODACTYL_EXTRA", "GH_TOKEN", "GITHUB_TOKEN", "NETLIFY_AUTH_TOKEN"} {
		t.Setenv(key, "hidden")
	}
	t.Setenv("KEEP_ME", "yes=please")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	const script = `#!/bin/sh
test "$KEEP_ME" = "yes=please" || exit 1
test -z "${PTERODACTYL_API_KEY+x}${PTERODACTYL_EXTRA+x}${GH_TOKEN+x}${GITHUB_TOKEN+x}${NETLIFY_AUTH_TOKEN+x}" || exit 2
`
	for _, name := range []string{"scripts/check.sh", "java"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := RunScripts(t.Context(), dir); err != nil {
		t.Error(err)
	}
	if _, _, err := Render(t.Context(), "test.jar", RenderOptions{MinecraftVersion: "1.21", Input: mapcheck.Input{ServerDir: dir}}); err != nil {
		t.Error(err)
	}
}

func TestCancelRunningScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	scripts := filepath.Join(dir, "scripts")
	if err := os.Mkdir(scripts, 0755); err != nil {
		t.Fatal(err)
	}
	const script = `touch started
while [ ! -f release ]; do sleep 0.05; done
`
	if err := os.WriteFile(filepath.Join(scripts, "wait.sh"), []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	var runErr error
	go func() {
		_, runErr = RunScripts(ctx, dir)
		close(done)
	}()
	defer func() {
		if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0644); err != nil {
			t.Error(err)
		}
		<-done
	}()
	deadline := time.After(3 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("script did not start")
		case <-done:
			t.Fatalf("script exited early: %v", runErr)
		case <-ticker.C:
		}
	}
	cancel()
	select {
	case <-done:
		if runErr == nil {
			t.Fatal("canceled script succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("running script ignored cancellation")
	}
}

func TestScriptOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "scripts"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"z.sh", "skip.txt", "a.sh"} {
		if err := os.WriteFile(filepath.Join(dir, "scripts", name), []byte("echo "+name+" >> order"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	warnings, err := RunScripts(t.Context(), dir)
	if err != nil || len(warnings) != 1 {
		t.Fatalf("scripts: %v, %v", warnings, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "order")); err != nil || string(data) != "a.sh\nz.sh\n" {
		t.Fatalf("script order: %q, %v", data, err)
	}
}
