package bluemap

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CLIJarName returns the expected jar filename for the given version.
func CLIJarName(version string) string {
	return fmt.Sprintf("bluemap-%s-cli.jar", version)
}

// Artifact describes the release asset. Empty fields select the default
// asset name and skip digest verification, respectively.
type Artifact struct {
	Version, AssetName, SHA256 string
}

// EnsureCLI returns the cached or newly downloaded jar. The local filename
// stays consistent even for releases with a capitalized asset name.
func EnsureCLI(ctx context.Context, dir string, a Artifact) (string, error) {
	return ensureCLI(ctx, dir, a, "https://github.com/BlueMap-Minecraft/BlueMap/releases/download")
}

func ensureCLI(ctx context.Context, dir string, a Artifact, baseURL string) (path string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	jarPath := filepath.Join(dir, CLIJarName(a.Version))
	if info, err := os.Lstat(jarPath); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("expected a regular file at %s", jarPath)
		}
		valid, err := checkCache(jarPath, info.Size(), a.SHA256)
		if err != nil {
			return "", fmt.Errorf("checking cached jar: %w", err)
		}
		if valid {
			fmt.Printf("  ✔  BlueMap CLI %s already cached (%s)\n", a.Version, formatSize(info.Size()))
			return jarPath, nil
		}
		if err := os.Remove(jarPath); err != nil {
			return "", fmt.Errorf("removing invalid cached jar: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if a.AssetName == "" {
		a.AssetName = CLIJarName(a.Version)
	}
	url := fmt.Sprintf("%s/v%s/%s", baseURL, a.Version, a.AssetName)
	fmt.Printf("  ⬇️  downloading BlueMap CLI %s\n", a.Version)
	fmt.Printf("     URL: %s\n", url)
	client := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", errors.New("invalid CLI download URL")
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		// GitHub redirects to signed URLs. Do not print the redirect target.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("downloading BlueMap CLI: %w", context.DeadlineExceeded)
		}
		return "", errors.New("BlueMap CLI request failed; check the release and connection")
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("CLI download returned status %d", resp.StatusCode)
	}
	f, err := os.CreateTemp(dir, ".bluemap-*.jar")
	if err != nil {
		return "", fmt.Errorf("creating temp file: %w", err)
	}
	defer os.Remove(f.Name())
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, digest), resp.Body)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("writing jar file: %w", err)
	}
	if written == 0 {
		return "", errors.New("downloaded an empty CLI jar")
	}
	if a.SHA256 != "" && !strings.EqualFold(a.SHA256, fmt.Sprintf("%x", digest.Sum(nil))) {
		return "", fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %x", a.AssetName, a.SHA256, digest.Sum(nil))
	}
	if err := os.Rename(f.Name(), jarPath); err != nil {
		return "", fmt.Errorf("renaming temp file: %w", err)
	}
	fmt.Printf("  ✔  downloaded %s\n", formatSize(written))
	return jarPath, nil
}

func checkCache(name string, size int64, want string) (bool, error) {
	if size == 0 || want == "" {
		return size > 0, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return false, err
	}
	digest := sha256.New()
	_, err = io.Copy(digest, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return false, err
	}
	return strings.EqualFold(want, fmt.Sprintf("%x", digest.Sum(nil))), nil
}

func formatSize(bytes int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case bytes >= GB:
		return fmt.Sprintf("%.2f GB", float64(bytes)/float64(GB))
	case bytes >= MB:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(MB))
	case bytes >= KB:
		return fmt.Sprintf("%.2f KB", float64(bytes)/float64(KB))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
