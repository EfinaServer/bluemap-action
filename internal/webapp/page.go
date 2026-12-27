package webapp

import (
	"crypto/sha256"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// Match just the value of each field in BlueMap's HTML, keeping the rest
// of the tag (including whitespace and any extra attributes) significant.
func meta(name string) *regexp.Regexp {
	return regexp.MustCompile(`<meta\s+(?:name|property)="` + name + `"\s+content="([^"]*)"`)
}

var (
	titles       = []*regexp.Regexp{regexp.MustCompile(`<title>([^<]*)</title>`), meta("og:title"), meta("og:site_name")}
	descriptions = []*regexp.Regexp{meta("description"), meta("og:description")}
	version      = meta("version")
	// Vite uses an eight-character URL-safe hash, including in source maps.
	hashed         = regexp.MustCompile(`-[\w-]{8}\.\w+(?:\.map)?$`)
	reference      = regexp.MustCompile(`(<(?:script|link)\s+(?:[^>]*\s)?(?:src|href)=["'](?:\.?/)?(assets/[\w.-]+-))([\w-]{8})(\.\w+)(["'])`)
	stockReference = regexp.MustCompile(`^assets/(?:index-[\w-]{8}\.(?:js|css)|favicon-[\w-]{8}\.png|manifest-[\w-]{8}\.webmanifest)$`)
)

// SHA-256 of normalized index.html from the official CLI webapp archives.
var stockPages = map[string]bool{
	"aa9dbcaeb10b6b3664952f00cce54b3e38bf0d30e4c2912c866f82cc9e80dcfb": true, // 5.0–5.7
	"c46459b686d215efae28cff9e64a8ad6523ecf7993079993ec2a8cece0f0b25e": true, // 5.8–5.11
	"5c17c289e6c14b698b3a9184e6247cc5b17f56a8eb1216202b46a32f0a6c89ab": true, // 5.12–5.31
}

func fingerprint(page string) string {
	page = strings.ReplaceAll(page, "\r\n", "\n")
	for _, group := range [][]*regexp.Regexp{titles, descriptions, {version}} {
		for _, field := range group {
			if m := field.FindStringSubmatchIndex(page); m != nil {
				page = page[:m[2]] + page[m[3]:]
			}
		}
	}
	page = reference.ReplaceAllString(page, `$1$4$5`)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(page)))
}

func brand(template, old string, o Options) string {
	expand := strings.NewReplacer("{minecraftVersion}", o.MinecraftVersion, "{projectName}", o.ProjectName)
	for _, group := range []struct {
		fields   []*regexp.Regexp
		override *string
	}{
		{titles, o.Title}, {descriptions, o.Description},
	} {
		for _, field := range group.fields {
			m := field.FindStringSubmatchIndex(template)
			if m == nil {
				continue
			}
			var value string
			if group.override != nil {
				value = expand.Replace(*group.override)
			} else if existing := field.FindStringSubmatch(old); existing != nil {
				value = html.UnescapeString(existing[1])
			} else {
				continue
			}
			template = template[:m[2]] + html.EscapeString(value) + template[m[3]:]
		}
	}
	return template
}

func references(page string) []string {
	var names []string
	for _, m := range reference.FindAllStringSubmatch(page, -1) {
		names = append(names, m[2]+m[3]+m[4])
	}
	return names
}
