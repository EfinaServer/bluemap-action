package bluemap

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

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
