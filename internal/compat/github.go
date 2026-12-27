package compat

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/worldversion"
)

type githubRelease struct {
	Tag    string `json:"tag_name"`
	Body   string `json:"body"`
	Assets []struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func (c *Checker) endpoint() (string, string) {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/"), c.Token
	}
	token := c.Token
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	return "https://api.github.com", token
}

func (c *Checker) fetch(ctx context.Context, version string, legacy bool) (Release, error) {
	base, token := c.endpoint()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/BlueMap-Minecraft/BlueMap/releases/tags/v"+version, nil)
	if err != nil {
		return Release{}, fmt.Errorf("%w: invalid API URL", ErrUnavailable)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Release{}, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
		}
		return Release{}, fmt.Errorf("%w: request failed for v%s", ErrUnavailable, version)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("%w: HTTP %d for v%s", ErrUnavailable, resp.StatusCode, version)
	}
	const maxResponse = 1 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Release{}, fmt.Errorf("%w: reading release for v%s", ErrUnavailable, version)
	}
	if len(b) > maxResponse {
		return Release{}, fmt.Errorf("%w: release response too large", ErrFormat)
	}
	var data githubRelease
	if err := json.Unmarshal(b, &data); err != nil {
		return Release{}, fmt.Errorf("%w: invalid GitHub release JSON", ErrFormat)
	}
	return data.parse(version, legacy)
}

func (g githubRelease) parse(version string, legacy bool) (Release, error) {
	if g.Tag != "v"+version {
		return Release{}, fmt.Errorf("%w: expected tag v%s", ErrFormat, version)
	}
	var r Release
	r.Version = version
	for _, a := range g.Assets {
		if a.Name != "bluemap-"+version+"-cli.jar" && a.Name != "BlueMap-"+version+"-cli.jar" {
			continue
		}
		if r.AssetName != "" {
			return Release{}, fmt.Errorf("%w: duplicate CLI asset", ErrFormat)
		}
		r.AssetName = a.Name
		if a.Digest != "" {
			sha, ok := strings.CutPrefix(a.Digest, "sha256:")
			if _, err := hex.DecodeString(sha); !ok || len(sha) != 64 || err != nil {
				return Release{}, fmt.Errorf("%w: invalid CLI asset digest", ErrFormat)
			}
			r.SHA256 = strings.ToLower(sha)
		}
	}
	if r.AssetName == "" {
		return Release{}, fmt.Errorf("%w: missing CLI asset for v%s", ErrFormat, version)
	}
	if legacy {
		r.MaxMinecraft = releases[0].MaxMinecraft
		return r, nil
	}
	limit, err := cliMaximum(g.Body, r.AssetName)
	if err != nil {
		return r, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	r.MaxMinecraft = limit
	return r, nil
}

// CLI and server plugin rows can advertise different Minecraft versions.
func cliMaximum(body, asset string) (string, error) {
	var maximum string
	for line := range strings.SplitSeq(body, "\n") {
		jar, description, ok := strings.Cut(line, "|")
		jar = strings.TrimSpace(jar)
		if !strings.HasSuffix(jar, "-cli.jar") {
			continue
		}
		if !ok || maximum != "" || !strings.EqualFold(jar, asset) {
			return "", fmt.Errorf("expected a unique row for %s", asset)
		}
		description = strings.TrimPrefix(strings.TrimSpace(description), "CLI for ")
		bounds, ok := strings.CutPrefix(description, "Minecraft ")
		if !ok {
			return "", fmt.Errorf("expected Minecraft range for %s", asset)
		}
		lower, upper, ok := strings.Cut(bounds, " - ")
		minVersion, err := worldversion.Parse(lower)
		if !ok || err != nil {
			return "", fmt.Errorf("invalid Minecraft range for %s", asset)
		}
		order, err := compareMinecraft(minVersion, upper)
		if err != nil || order > 0 {
			return "", fmt.Errorf("invalid Minecraft range for %s", asset)
		}
		maximum = upper
	}
	if maximum == "" {
		return "", fmt.Errorf("missing row for %s", asset)
	}
	return maximum, nil
}
