package webapp

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var assignment = regexp.MustCompile(`^([\w-]+)\s*[:=]\s*("(?:[^"\\]|\\.)*"|[\w./-]+|\[[^\]]*\]?)[ \t]*,?\s*(?:(?:#|//).*)?$`)

// SkipReason explains why BlueMap will not manage the default web directory.
// Only interpret the flat, literal settings used in the CLI's webapp.conf.
// Includes, substitutions and ambiguous overrides require a HOCON parser.
func SkipReason(serverDir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(serverDir, "config", "webapp.conf"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var enabled, webroot string
	inArray := false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if inArray {
			if line == "]" || line == "]," {
				inArray = false
			}
			continue
		}
		m := assignment.FindStringSubmatch(line)
		if m == nil {
			return "", fmt.Errorf("unsupported syntax")
		}
		value := m[2]
		switch m[1] {
		case "enabled":
			if enabled != "" || (value != "true" && value != "false") {
				return "", fmt.Errorf("ambiguous enabled setting")
			}
			enabled = value
		case "webroot":
			if webroot != "" || strings.HasPrefix(value, "[") {
				return "", fmt.Errorf("ambiguous webroot setting")
			}
			if strings.HasPrefix(value, `"`) {
				value, err = strconv.Unquote(value)
				if err != nil {
					return "", fmt.Errorf("invalid webroot")
				}
			}
			webroot = filepath.Clean(value)
		default:
			inArray = strings.HasPrefix(value, "[") && !strings.HasSuffix(value, "]")
		}
	}
	if inArray {
		return "", fmt.Errorf("unterminated array")
	}
	if enabled == "false" {
		return "webapp.conf has enabled: false", nil
	}
	if webroot != "" && webroot != "web" {
		return fmt.Sprintf("webapp.conf uses non-default webroot %q", webroot), nil
	}
	return "", nil
}
