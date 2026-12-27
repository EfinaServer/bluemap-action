package notice

import (
	"bytes"
	"slices"
	"testing"
)

func TestCollectorLocal(t *testing.T) {
	var stdout, stderr bytes.Buffer
	c := New(&stdout, &stderr, false)
	c.Warning("Config", "Unknown key")
	c.Error("Render", "Render failed")
	c.PrintTotal()

	if stdout.Len() != 0 {
		t.Errorf("unexpected stdout: %q", stdout.String())
	}
	want := "warning: Config: Unknown key\nerror: Render: Render failed\nNotices: 2 (warnings: 1, errors: 1)\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}

	wantEntries := []Entry{
		{Level: LevelWarning, Title: "Config", Message: "Unknown key"},
		{Level: LevelError, Title: "Render", Message: "Render failed"},
	}
	entries := c.Entries()
	if !slices.Equal(entries, wantEntries) {
		t.Fatalf("entries = %v, want %v", entries, wantEntries)
	}
	entries[0].Title = "changed"
	if !slices.Equal(c.Entries(), wantEntries) {
		t.Errorf("modifying entries changed the collector: %v", c.Entries())
	}
}

func TestCollectorGitHubActions(t *testing.T) {
	var stdout, stderr bytes.Buffer
	c := New(&stdout, &stderr, true)
	title := "Title%0A\r\n:,x"
	message := "Data%0A\r\n::error title=Injected::x,y"
	c.Warning(title, message)
	c.Error(title, message)
	c.PrintTotal()

	want := "::warning title=Title%250A%0D%0A%3A%2Cx::Data%250A%0D%0A::error title=Injected::x,y\n" +
		"::error title=Title%250A%0D%0A%3A%2Cx::Data%250A%0D%0A::error title=Injected::x,y\n" +
		"Notices: 2 (warnings: 1, errors: 1)\n"
	if stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("unexpected stderr: %q", stderr.String())
	}
	if entry := c.Entries()[0]; entry.Title != title || entry.Message != message {
		t.Errorf("entry did not preserve original text: %+v", entry)
	}
}
