// Package compat checks the Minecraft versions supported by BlueMap CLI.
package compat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/EfinaServer/bluemap-action/internal/worldversion"
)

var (
	ErrUnsupported = errors.New("unsupported Minecraft version")
	ErrFormat      = errors.New("unrecognized version or release format")
	ErrUnavailable = errors.New("GitHub release unavailable")
)

type Release struct {
	Version      string
	AssetName    string
	SHA256       string // Lowercase hex, or empty if the jar has no published digest.
	MaxMinecraft string
}

// Checker shares release lookups between preflight and download. Its zero
// value uses the public GitHub API with GH_TOKEN if set.
type Checker struct {
	Client  *http.Client
	BaseURL string
	Token   string
	cache   sync.Map
}

func lookup(version string) (Release, bool) {
	for _, r := range releases {
		if r.Version == version {
			return r, true
		}
	}
	return Release{}, false
}

// Resolve returns the exact asset name even when no digest is available.
// A Checker makes at most one GitHub request per unlisted tag. If only
// the support range is malformed, the verified asset metadata accompanies
// ErrFormat so callers can still verify the jar with version checks off.
func (c *Checker) Resolve(ctx context.Context, blueMapVersion string) (Release, error) {
	version := strings.TrimPrefix(blueMapVersion, "v")
	if r, ok := lookup(version); ok {
		return r, nil
	}
	bm, err := worldversion.ParseBlueMap(version)
	if err != nil {
		return Release{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if err := ctx.Err(); err != nil {
		return Release{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	fetch, _ := c.cache.LoadOrStore(version, sync.OnceValues(func() (Release, error) {
		return c.fetch(ctx, version, beforeFirst(bm))
	}))
	return fetch.(func() (Release, error))()
}

func beforeFirst(v worldversion.Version) bool {
	first, _ := worldversion.ParseBlueMap(releases[0].Version)
	order, _ := worldversion.Compare(v, first)
	return order < 0
}

func compareMinecraft(v worldversion.Version, limit string) (int, error) {
	maxVersion, err := worldversion.Parse(limit)
	if err != nil {
		return 0, err
	}
	return worldversion.Compare(v, maxVersion)
}

// MinimumBlueMap reports the earliest entry in the reviewed CLI table
// whose advertised Minecraft ceiling covers mcVersion.
func MinimumBlueMap(mcVersion string) (string, bool) {
	mc, err := worldversion.Parse(mcVersion)
	if err != nil {
		return "", false
	}
	for _, r := range releases {
		order, err := compareMinecraft(mc, r.MaxMinecraft)
		if err != nil {
			return "", false
		}
		if order <= 0 {
			return r.Version, true
		}
	}
	return "", false
}

// Check validates the configured versions before downloading a world backup.
func (c *Checker) Check(ctx context.Context, blueMapVersion, mcVersion string) error {
	version := strings.TrimPrefix(blueMapVersion, "v")
	mc, err := worldversion.Parse(mcVersion)
	if err != nil {
		r, _ := lookup(version)
		return checkError(version, mcVersion, r.MaxMinecraft, fmt.Errorf("%w: %w", ErrFormat, err))
	}
	limit, err := c.ceiling(ctx, version, mc)
	if err != nil {
		return checkError(version, mcVersion, "", err)
	}
	order, err := compareMinecraft(mc, limit)
	if err != nil {
		return checkError(version, mcVersion, limit, fmt.Errorf("%w: %w", ErrFormat, err))
	}
	if order > 0 {
		return checkError(version, mcVersion, limit, ErrUnsupported)
	}
	return nil
}

func (c *Checker) ceiling(ctx context.Context, version string, mc worldversion.Version) (string, error) {
	if r, ok := lookup(version); ok {
		return r.MaxMinecraft, nil
	}
	bm, err := worldversion.ParseBlueMap(version)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrFormat, err)
	}
	if beforeFirst(bm) {
		return releases[0].MaxMinecraft, nil
	}
	last := releases[len(releases)-1]
	latest, _ := worldversion.ParseBlueMap(last.Version)
	if order, _ := worldversion.Compare(bm, latest); order > 0 {
		order, err := compareMinecraft(mc, last.MaxMinecraft)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrFormat, err)
		}
		if order <= 0 {
			return last.MaxMinecraft, nil
		}
	}
	r, err := c.Resolve(ctx, version)
	return r.MaxMinecraft, err
}

func checkError(bm, mc, limit string, cause error) error {
	if limit == "" {
		limit = "unknown (latest verified: " + releases[len(releases)-1].MaxMinecraft + ")"
	}
	minimum, ok := MinimumBlueMap(mc)
	if !ok {
		minimum = "unknown"
	}
	advice := "Set bluemap_version to a release that supports this Minecraft version."
	if !errors.Is(cause, ErrUnsupported) {
		advice = `Check bluemap_version, update bluemap-action or temporarily set version_check = "off".`
	} else if ok {
		advice = fmt.Sprintf("Set bluemap_version = %q or newer.", minimum)
	}
	return fmt.Errorf("BlueMap %q with Minecraft %q: %w (Minecraft maximum: %s, minimum BlueMap: %s). %s", bm, mc, cause, limit, minimum, advice)
}
