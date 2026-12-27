// Package notice collects diagnostics and emits them for the CLI.
package notice

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

const (
	LevelWarning = "warning"
	LevelError   = "error"
)

// Entry is a diagnostic with its original, unescaped text.
type Entry struct {
	Level   string
	Title   string
	Message string
}

// Collector records diagnostics in order and prints them as they are added.
type Collector struct {
	output        io.Writer
	githubActions bool
	entries       []Entry
}

// New creates a collector that writes to stderr locally and stdout in GitHub Actions.
func New(stdout, stderr io.Writer, githubActions bool) *Collector {
	output := stderr
	if githubActions {
		output = stdout
	}
	return &Collector{output: output, githubActions: githubActions}
}

// Warning records and prints a warning.
func (c *Collector) Warning(title, message string) {
	c.add(LevelWarning, title, message)
}

// Error records and prints an error.
func (c *Collector) Error(title, message string) {
	c.add(LevelError, title, message)
}

// Entries returns a copy of the recorded diagnostics.
func (c *Collector) Entries() []Entry {
	return slices.Clone(c.entries)
}

// PrintTotal logs the current counts of warnings and errors.
func (c *Collector) PrintTotal() {
	warnings := 0
	for _, entry := range c.entries {
		if entry.Level == LevelWarning {
			warnings++
		}
	}
	count := len(c.entries)
	fmt.Fprintf(c.output, "Notices: %d (warnings: %d, errors: %d)\n", count, warnings, count-warnings)
}

var (
	escapeMessage = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
	escapeTitle   = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")
)

func (c *Collector) add(level, title, message string) {
	c.entries = append(c.entries, Entry{Level: level, Title: title, Message: message})
	if c.githubActions {
		fmt.Fprintf(c.output, "::%s title=%s::%s\n", level, escapeTitle.Replace(title), escapeMessage.Replace(message))
		return
	}
	fmt.Fprintf(c.output, "%s: %s: %s\n", level, title, message)
}
