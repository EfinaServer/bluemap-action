package mapcheck

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type settings struct {
	world, dimension                  string
	hasWorld                          bool // An empty path is distinct from null.
	storage, storageType, compression string
}

func setting(key string) bool {
	switch key {
	case "world", "dimension", "storage", "storage-type", "compression":
		return true
	}
	return false
}

// JSON is a subset of this grammar. Validate its stricter syntax first, then
// walk both formats alike so duplicate keys are visible before any merging.
func parse(data []byte, isJSON bool) (settings, bool) {
	if !utf8.Valid(data) || (isJSON && !json.Valid(data)) {
		return settings{}, false
	}
	p := parser{rest: string(data), isJSON: isJSON, settings: settings{storage: "file", storageType: "file"}}
	p.space()
	end := ""
	if p.take("{") {
		end = "}"
	} else if isJSON {
		return settings{}, false
	}
	if !p.container(end, 0) {
		return settings{}, false
	}
	p.space()
	return p.settings, p.rest == ""
}

type parser struct {
	rest     string
	isJSON   bool
	settings settings
}

func (p *parser) take(s string) bool {
	if !strings.HasPrefix(p.rest, s) {
		return false
	}
	p.rest = p.rest[len(s):]
	return true
}

// A newline outside a string can separate fields in HOCON.
func (p *parser) space() (newline bool) {
	for len(p.rest) > 0 {
		switch {
		case p.take(" "), p.take("\t"), p.take("\r"):
		case p.take("\n"):
			newline = true
		case p.take("#"), p.take("//"):
			_, p.rest, newline = strings.Cut(p.rest, "\n")
		default:
			return newline
		}
	}
	return newline
}

// end is empty for a root without braces. Require a separator or the end
// of this container after every value, rejecting concatenation anywhere.
func (p *parser) container(end string, depth int) bool {
	if depth > 128 {
		return false
	}
	seen := make(map[string]bool)
	p.space()
	for p.rest != "" && (end == "" || !strings.HasPrefix(p.rest, end)) {
		key := ""
		if end != "]" {
			var ok bool
			key, ok = p.literal()
			if !ok || seen[key] {
				return false
			}
			first, _, dotted := strings.Cut(key, ".")
			if !p.isJSON && (key == "include" || (depth == 0 && dotted && setting(first))) {
				return false
			}
			seen[key] = true
			p.space()
			if !p.take(":") && !p.take("=") && !strings.HasPrefix(p.rest, "{") {
				return false
			}
			if p.space() && !p.isJSON && depth == 0 && setting(key) {
				return false
			}
		}
		if !p.value(key, depth) {
			return false
		}
		newline := p.space()
		if p.take(",") {
			p.space()
		} else if !newline {
			break
		}
	}
	return p.take(end)
}

func (p *parser) value(key string, depth int) bool {
	target := depth == 0 && setting(key)
	if !target {
		switch {
		case p.take("{"):
			return p.container("}", depth+1)
		case p.take("["):
			return p.container("]", depth+1)
		case p.take(`"""`):
			var ok bool
			_, p.rest, ok = strings.Cut(p.rest, `"""`)
			return ok
		}
	}
	quoted := strings.HasPrefix(p.rest, `"`)
	value, ok := p.literal()
	if !ok || !target || (!quoted && value == "null") {
		return ok
	}
	// Configurate coerces bare numbers (e.g. 001 becomes the path "1").
	if !quoted {
		if _, err := strconv.ParseFloat(value, 64); p.isJSON || err == nil {
			return false
		}
	}
	if strings.ContainsAny(value, "\x00\ufffd") {
		return false
	}
	switch key {
	case "world":
		p.settings.world, p.settings.hasWorld = value, true
	case "dimension":
		if value == "" {
			return false
		}
		p.settings.dimension = value
	case "storage":
		p.settings.storage = value
	case "storage-type":
		p.settings.storageType = value
	case "compression":
		p.settings.compression = value
	}
	return true
}

func (p *parser) literal() (string, bool) {
	s := p.rest
	if p.take(`"`) {
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '"':
				var v string
				p.rest = s[i+1:]
				err := json.Unmarshal([]byte(s[:i+1]), &v)
				return v, err == nil
			}
		}
		return "", false
	}
	for i, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff' ||
			strings.ContainsRune("{}[]:=,\"#$`^?!@*&\\", r) ||
			(r == '+' && !p.isJSON) || strings.HasPrefix(s[i:], "//") {
			p.rest = s[i:]
			return s[:i], i != 0
		}
	}
	p.rest = ""
	return s, s != ""
}
