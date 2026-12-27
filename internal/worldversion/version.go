// Package worldversion reads Minecraft save metadata and compares game versions.
package worldversion

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type stage int

const (
	weekly stage = iota
	blueMapPre
	snapshot
	pre
	rc
	release
)

type Version struct {
	raw    string
	parts  []uint64
	stage  stage
	number uint64
}

func (v Version) String() string { return v.raw }

var (
	weekPattern      = regexp.MustCompile(`^[0-9]{2}w(0[1-9]|[1-4][0-9]|5[0-3])[a-z]$`)
	minecraftPattern = regexp.MustCompile(`^([0-9.]+)(?:(-snapshot-| Snapshot |-pre-?| Pre-Release |-rc-?| Release Candidate )([0-9]+))?$`)
	blueMapPattern   = regexp.MustCompile(`^([0-9.]+)(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$`)
)

// Parse accepts Minecraft CLI IDs and their display names in level.dat.
func Parse(s string) (Version, error) {
	if weekPattern.MatchString(s) {
		return Version{raw: s, stage: weekly}, nil
	}
	m := minecraftPattern.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("invalid Minecraft version %q", s)
	}
	v, err := parseNumbers(s, m[1])
	if err != nil || m[2] == "" {
		return v, err
	}
	switch m[2] {
	case "-snapshot-", " Snapshot ":
		v.stage = snapshot
	case "-pre", "-pre-", " Pre-Release ":
		v.stage = pre
	case "-rc", "-rc-", " Release Candidate ":
		v.stage = rc
	}
	v.number, err = strconv.ParseUint(m[3], 10, 32)
	if err != nil {
		return Version{}, fmt.Errorf("invalid prerelease number in %q: %w", s, err)
	}
	return v, nil
}

// ParseBlueMap accepts a tag without its leading v. Only the order relative
// to stable releases is defined for arbitrary BlueMap prerelease suffixes.
func ParseBlueMap(s string) (Version, error) {
	m := blueMapPattern.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("invalid BlueMap version %q", s)
	}
	v, err := parseNumbers(s, m[1])
	if err == nil && m[2] != "" {
		v.stage = blueMapPre
	}
	return v, err
}

func parseNumbers(raw, core string) (Version, error) {
	v := Version{raw: raw, stage: release}
	for part := range strings.SplitSeq(core, ".") {
		n, err := strconv.ParseUint(part, 10, 32)
		if err != nil {
			return Version{}, fmt.Errorf("invalid numeric component in %q: %w", raw, err)
		}
		v.parts = append(v.parts, n)
	}
	return v, nil
}

// Compare returns -1, 0 or 1, padding missing numeric parts with zeros.
func Compare(a, b Version) (int, error) {
	if a.raw == "" || b.raw == "" {
		return 0, fmt.Errorf("uninitialized version")
	}
	if a.raw == b.raw {
		return 0, nil
	}
	if a.stage == weekly || b.stage == weekly {
		return 0, fmt.Errorf("cannot order weekly snapshots: %s and %s", a, b)
	}
	for i := 0; i < max(len(a.parts), len(b.parts)); i++ {
		var x, y uint64
		if i < len(a.parts) {
			x = a.parts[i]
		}
		if i < len(b.parts) {
			y = b.parts[i]
		}
		if x != y {
			return cmp.Compare(x, y), nil
		}
	}
	if a.stage == blueMapPre && b.stage == blueMapPre {
		return 0, fmt.Errorf("cannot order BlueMap prereleases: %s and %s", a, b)
	}
	if a.stage != b.stage {
		return cmp.Compare(a.stage, b.stage), nil
	}
	return cmp.Compare(a.number, b.number), nil
}
