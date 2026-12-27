package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/EfinaServer/bluemap-action/internal/analyzer"
	"github.com/EfinaServer/bluemap-action/internal/notice"
	"github.com/EfinaServer/bluemap-action/internal/pterodactyl"
)

func TestSummary(t *testing.T) {
	sum := buildSummary{toolVersion: "test-version", backup: &pterodactyl.Backup{Name: "Week | 1\r\nDaily"}, worldRows: []analyzer.WorldSummaryRow{{Label: "test|`world\n"}}}
	var out bytes.Buffer
	entries := []notice.Entry{{Level: notice.LevelWarning, Title: "First", Message: "notice"}, {Level: notice.LevelError, Title: "Build failed", Message: "reason"}}
	if err := sum.write(&out, entries); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"test-version", "Week &#124; 1<br>Daily", "test&#124;&#96;world<br>", "Total Size** | N/A", "Size** | 0 B", "Rendered At** | N/A", "Download + Extraction** | N/A", "BlueMap CLI Duration** | N/A", "TOTAL** | **N/A", "File Count** | N/A"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if !strings.Contains(s, "reason") || strings.Index(s, "reason") >= strings.Index(s, "notice") || strings.Index(s, "notice") >= strings.Index(s, "Server Configuration") {
		t.Errorf("unexpected notice order: %s", s)
	}
}
