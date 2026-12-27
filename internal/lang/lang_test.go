package lang

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Only parse the subset used by the four BlueMap translations. Treat the
// multiline HTML in info.content as one value.
func translationKeys(t *testing.T, content string) []string {
	t.Helper()
	var keys, stack []string
	multiline := false
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		switch {
		case multiline:
			multiline = line != `"""`
		case line == "{" || line == "" || strings.HasPrefix(line, "//"):
		case line == "}":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			key, value, ok := strings.Cut(line, " ")
			if !ok {
				t.Fatalf("unexpected line %q", line)
			}
			key = strings.TrimSuffix(key, ":")
			if value == "{" {
				stack = append(stack, key)
				continue
			}
			keys = append(keys, strings.Join(append(stack, key), "."))
			multiline = value == `"""`
		}
	}
	if multiline || len(stack) != 0 {
		t.Fatal("unterminated translation")
	}
	slices.Sort(keys)
	return keys
}

func TestDeploy(t *testing.T) {
	dir := t.TempDir()
	cfg := DeployConfig{ToolVersion: "tool-test", MinecraftVersion: "mc-test", RenderTime: "time-test", ProjectName: "name-test"}
	if err := Deploy(dir, cfg); err != nil {
		t.Fatal(err)
	}

	// Each row records a leaf key and the locales that ship it in v5.31.
	expected := make(map[string][]string)
	for line := range strings.Lines(read(t, "testdata/v5.31.keys")) {
		fields := strings.Fields(line)
		for _, locale := range fields[1:] {
			expected[locale] = append(expected[locale], fields[0])
		}
	}
	settings := read(t, filepath.Join(dir, "settings.conf"))
	var locales []string
	for _, match := range regexp.MustCompile(`locale:\s*"([^"]+)"`).FindAllStringSubmatch(settings, -1) {
		locales = append(locales, match[1])
	}
	if !slices.Equal(locales, []string{"en", "zh-CN", "zh-TW", "zh-HK"}) {
		t.Fatalf("unexpected locales %v", locales)
	}
	for _, locale := range locales {
		t.Run(locale, func(t *testing.T) {
			content := read(t, filepath.Join(dir, locale+".conf"))
			want := expected[locale]
			if got := translationKeys(t, content); !slices.Equal(got, want) {
				t.Errorf("got keys %v, want %v", got, want)
			}
			for _, s := range []string{cfg.RenderTime, cfg.MinecraftVersion, cfg.ToolVersion, "{version}", "{map}", "bluemap-action", "Netlify"} {
				if !strings.Contains(content, s) {
					t.Errorf("missing %q", s)
				}
			}
			for _, key := range []string{"{toolVersion}", "{minecraftVersion}", "{renderTime}", "{projectName}"} {
				if strings.Contains(content, key) {
					t.Errorf("unexpanded placeholder %q", key)
				}
			}
			if locale == "zh-TW" && !strings.Contains(content, "</kbd>（滾動）") {
				t.Error("missing corrected closing tag")
			}
			if locale == "zh-CN" && !strings.Contains(content, "button: \"显示区块边界\"\n") {
				t.Error("missing chunk borders button or trailing whitespace")
			}
		})
	}
}
