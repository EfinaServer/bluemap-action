package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/analyzer"
	"github.com/EfinaServer/bluemap-action/internal/config"
	"github.com/EfinaServer/bluemap-action/internal/notice"
	"github.com/EfinaServer/bluemap-action/internal/pterodactyl"
)

// fmtDuration formats a duration as a human-readable string (e.g. "1m 23s").
func fmtDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	if h > 0 {
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// buildSummary collects data during the run for the GitHub Step Summary.
type buildSummary struct {
	force       bool
	forceMaps   []string
	toolVersion string
	projectName string
	config      config.ServerConfig
	backup      *pterodactyl.Backup
	downloadDur *time.Duration
	renderDur   *time.Duration
	renderedAt  string
	worldRows   []analyzer.WorldSummaryRow
	worldTotal  *int64
	web         *analyzer.WebOutputReport
}

// GitHub tables treat a pipe inside a code span as a column separator.
var escapeCell = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "&#124;", "`", "&#96;", "\r\n", "<br>", "\r", "<br>", "\n", "<br>")

func cell(s string) string {
	if s == "" {
		return "N/A"
	}
	return escapeCell.Replace(s)
}

func duration(d *time.Duration) string {
	if d == nil {
		return "N/A"
	}
	return fmtDuration(*d)
}

func (s *buildSummary) write(w io.Writer, entries []notice.Entry) error {
	var out strings.Builder
	out.WriteString("## 🗺 BlueMap Build Summary\n\n")
	// Show the failure first even if warnings arrived earlier.
	for _, level := range []string{notice.LevelError, notice.LevelWarning} {
		for _, entry := range entries {
			if entry.Level == level {
				fmt.Fprintf(&out, "- **%s** %s — %s\n", level, cell(entry.Title), cell(entry.Message))
			}
		}
	}
	section := func(title string) {
		fmt.Fprintf(&out, "\n### %s\n\n| Property | Value |\n|:---|:---|\n", title)
	}
	row := func(label, value string) {
		fmt.Fprintf(&out, "| **%s** | %s |\n", label, cell(value))
	}
	section("📋 Server Configuration")
	row("Tool Version", s.toolVersion)
	row("Project", s.projectName)
	row("Server ID", s.config.ServerID)
	row("Server Type", s.config.ServerType)
	row("World", s.config.WorldName)
	row("Minecraft", s.config.MinecraftVersion)
	version := s.config.BlueMapVersion
	if version != "" {
		version = "v" + version
	}
	row("BlueMap CLI", version)
	row("Rendered At", s.renderedAt)

	section("💾 Backup")
	var name, uuid, size string
	if s.backup != nil {
		name, uuid, size = s.backup.Name, s.backup.UUID, analyzer.FormatSize(s.backup.Bytes)
	}
	row("Name", name)
	row("UUID", uuid)
	row("Size", size)
	row("Download + Extraction", duration(s.downloadDur))

	section("🔨 Render")
	row("Force Render", fmt.Sprint(s.force))
	maps := strings.Join(s.forceMaps, ", ")
	if s.force && len(s.forceMaps) == 0 {
		maps = "All"
	}
	row("Force Maps", maps)
	row("BlueMap CLI Duration", duration(s.renderDur))

	out.WriteString("\n### 🌍 World Sizes\n\n| World | Size |\n|:---|---:|\n")
	for _, world := range s.worldRows {
		size := "*(not found)*"
		if world.Found {
			size = analyzer.FormatSize(world.Size)
		}
		fmt.Fprintf(&out, "| %s | %s |\n", cell(world.Label), size)
	}
	total := "N/A"
	if s.worldTotal != nil {
		total = analyzer.FormatSize(*s.worldTotal)
	}
	fmt.Fprintf(&out, "| **TOTAL** | **%s** |\n", total)

	section("📊 Web Output")
	var webSize, count, largest string
	if s.web != nil {
		webSize = analyzer.FormatSize(s.web.TotalSize)
		count = fmt.Sprint(s.web.FileCount)
		largest = analyzer.FormatSize(s.web.MaxFileSize)
	}
	row("Total Size", webSize)
	row("File Count", count)
	row("Largest File", largest)
	out.WriteString("\n")
	_, err := io.WriteString(w, out.String())
	return err
}

func writeGitHubSummary(path string, sum *buildSummary, entries []notice.Entry) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return errors.Join(sum.write(f, entries), f.Close())
}
