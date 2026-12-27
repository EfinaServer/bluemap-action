package extractor

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// minParallelSize is the minimum backup size to trigger parallel download.
	// Small files are not worth the overhead of spawning multiple connections.
	minParallelSize = 64 << 20 // 64 MB
)

// DownloadOptions configures the download behavior.
type DownloadOptions struct {
	Mode        string // "auto", "parallel", "single"
	Connections int    // 0 = auto (size-based scaling), >0 = manual override (1-32)
}

// connectionCount returns the number of parallel download connections to use
// based on the file size. Larger files benefit from more connections because a
// single HTTP stream rarely saturates a high-bandwidth link.
func connectionCount(contentLength int64) int {
	switch {
	case contentLength < 256<<20: // < 256 MiB
		return 2
	case contentLength < 1<<30: // 256 MiB – 1 GiB
		return 4
	case contentLength < 4<<30: // 1 GiB – 4 GiB
		return 8
	default: // >= 4 GiB
		return 12
	}
}

// DownloadAndExtractWorlds downloads a backup from the given URL and extracts
// only the specified world directories into outputDir.
//
// opts.Mode selects the download strategy:
//   - "auto"     — probe the server; use parallel if it supports Range requests
//     and the file is ≥ 64 MB, otherwise stream directly (no temp file).
//   - "parallel" — force parallel download; returns an error if the server does
//     not support Range requests or does not report Content-Length.
//   - "single"   — force a single HTTP connection and stream the response body
//     directly into the tar reader without writing a temp file to disk.
//
// opts.Connections overrides the automatic connection count when > 0.
//
// The backup is expected to be a tar.gz archive. World folders are matched by
// checking if a tar entry path starts with one of the world names (e.g.
// "world/", "world_nether/").
func DownloadAndExtractWorlds(ctx context.Context, downloadURL, outputDir string, worlds []string, opts DownloadOptions) error {
	if opts.Mode == "single" {
		fmt.Println("  → single-connection download (streaming, forced)")
		return downloadStreamExtract(ctx, downloadURL, outputDir, worlds)
	}
	size, rangeOK, err := probeDownload(ctx, downloadURL)
	if err != nil {
		return fmt.Errorf("probing download URL: %w", err)
	}
	forced := opts.Mode == "parallel"
	if forced && !rangeOK {
		return errors.New("server does not support HTTP Range requests; cannot use parallel download mode")
	}
	if rangeOK && (forced || size >= minParallelSize) {
		workers := opts.Connections
		if workers <= 0 {
			workers = connectionCount(size)
		}
		workers = int(min(int64(workers), size))
		reason := ""
		if forced {
			reason = ", forced"
		}
		fmt.Printf("  → parallel download (%d connections, %s%s)\n", workers, formatBytes(size), reason)
		return parallelDownloadAndExtract(ctx, downloadURL, outputDir, worlds, size, workers)
	}
	if rangeOK {
		fmt.Printf("  → single-connection download (%s, below %s parallel threshold)\n", formatBytes(size), formatBytes(minParallelSize))
	} else if size > 0 {
		fmt.Printf("  → single-connection download (%s, server does not support Range requests)\n", formatBytes(size))
	} else {
		fmt.Println("  → single-connection download (size unknown, server does not support Range requests)")
	}
	return downloadStreamExtract(ctx, downloadURL, outputDir, worlds)
}

// parallelDownloadAndExtract downloads the file in parallel into a temp file,
// then extracts worlds from it. The temp file is removed on return.
func parallelDownloadAndExtract(ctx context.Context, downloadURL, outputDir string, worlds []string, contentLength int64, numWorkers int) (err error) {
	// Create a temp file in outputDir for the downloaded archive.
	// Using the same filesystem avoids cross-device rename issues and keeps
	// disk usage predictable.
	tmpFile, err := os.CreateTemp(outputDir, ".backup-*.tar.gz")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if err := downloadParallel(ctx, downloadURL, tmpFile, contentLength, numWorkers); err != nil {
		return errors.Join(fmt.Errorf("parallel download: %w", err), tmpFile.Close())
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("closing temp file: %w", err)
	}

	// Re-open the temp file for sequential extraction.
	f, err := os.Open(tmpPath)
	if err != nil {
		return fmt.Errorf("opening downloaded archive: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()

	return extractWorlds(f, outputDir, worlds)
}

// downloadStreamExtract downloads via a single HTTP connection and pipes the
// response body directly into the tar reader — no temp file is written to disk.
func downloadStreamExtract(ctx context.Context, downloadURL, outputDir string, worlds []string) (err error) {
	resp, err := getBackup(ctx, &http.Client{Timeout: 30 * time.Minute}, downloadURL, "")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned status %d", resp.StatusCode)
	}
	const limit = 10 << 30
	if resp.ContentLength > limit {
		return fmt.Errorf("compressed backup exceeds the %s streaming limit", formatBytes(limit))
	}
	return extractStream(resp.Body, outputDir, worlds, limit)
}

func extractStream(r io.Reader, outputDir string, worlds []string, limit int64) error {
	limited := &io.LimitedReader{R: r, N: limit + 1}
	err := extractWorlds(limited, outputDir, worlds)
	if limited.N == 0 {
		return fmt.Errorf("compressed backup exceeds the %s streaming limit", formatBytes(limit))
	}
	return err
}

// Never include the signed URL in diagnostics, even inside a wrapped url.Error.
func getBackup(ctx context.Context, client *http.Client, url, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("invalid backup download URL")
	}
	req.Header.Set("Accept-Encoding", "identity")
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("backup request: %w", context.DeadlineExceeded)
		}
		return nil, errors.New("backup request failed; check the download URL and connection")
	}
	return resp, nil
}

// Probe with GET because a signed URL may not be valid for HEAD.
func probeDownload(ctx context.Context, url string) (size int64, supported bool, err error) {
	resp, err := getBackup(ctx, &http.Client{Timeout: 30 * time.Second}, url, "bytes=0-0")
	if err != nil {
		return 0, false, err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.ContentLength, false, nil
	case http.StatusPartialContent:
		header := resp.Header.Get("Content-Range")
		_, raw, _ := strings.Cut(header, "/")
		size, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || size <= 0 || !matchesRange(resp, 0, 0, size) {
			return 0, false, errors.New("invalid Content-Range for backup probe")
		}
		n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 2))
		if err != nil {
			return 0, false, err
		}
		if n != 1 {
			return 0, false, fmt.Errorf("expected one byte from backup probe, got %d", n)
		}
		return size, true, nil
	default:
		return 0, false, fmt.Errorf("backup probe returned status %d", resp.StatusCode)
	}
}

func matchesRange(resp *http.Response, start, end, total int64) bool {
	values := resp.Header.Values("Content-Range")
	return len(values) == 1 && strings.EqualFold(values[0], fmt.Sprintf("bytes %d-%d/%d", start, end, total))
}

// downloadParallel downloads the resource at url using numWorkers parallel
// HTTP Range requests and writes the result into f (pre-truncated to
// contentLength bytes). A progress line is printed every 5 seconds.
func downloadParallel(ctx context.Context, url string, f *os.File, contentLength int64, numWorkers int) error {
	// Pre-allocate the file so each worker can WriteAt its own section
	// without interfering with others.
	if err := f.Truncate(contentLength); err != nil {
		return fmt.Errorf("pre-allocating %s: %w", formatBytes(contentLength), err)
	}

	chunkSize := contentLength / int64(numWorkers)

	var (
		wg         sync.WaitGroup
		downloaded atomic.Int64
	)

	// Progress reporter goroutine.
	progressDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				got := downloaded.Load()
				pct := float64(got) / float64(contentLength) * 100
				fmt.Printf("  → %s / %s (%.0f%%)\n",
					formatBytes(got), formatBytes(contentLength), pct)
			case <-progressDone:
				return
			}
		}
	}()
	defer close(progressDone)

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	sharedClient := &http.Client{Timeout: 30 * time.Minute}

	for i := 0; i < numWorkers; i++ {
		start := int64(i) * chunkSize
		end := start + chunkSize - 1
		if i == numWorkers-1 {
			end = contentLength - 1
		}

		wg.Go(func() {
			if err := downloadChunk(ctx, sharedClient, url, f, start, end, contentLength, &downloaded); err != nil {
				cancel(fmt.Errorf("worker %d (bytes %d-%d): %w", i, start, end, err))
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

// downloadChunk fetches bytes [start, end] from url using a Range request and
// writes them into f at the correct offset. downloaded is updated atomically
// as bytes arrive.
func downloadChunk(ctx context.Context, client *http.Client, url string, f *os.File, start, end, total int64, downloaded *atomic.Int64) (err error) {
	resp, err := getBackup(ctx, client, url, fmt.Sprintf("bytes=%d-%d", start, end))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("expected 206 Partial Content, got %d", resp.StatusCode)
	}
	if !matchesRange(resp, start, end, total) {
		return fmt.Errorf("unexpected Content-Range; expected bytes %d-%d/%d", start, end, total)
	}
	buf := make([]byte, 256<<10) // 256 KB read buffer per worker
	offset := start
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if int64(n) > end+1-offset {
				return errors.New("received more bytes than requested")
			}
			if _, writeErr := f.WriteAt(buf[:n], offset); writeErr != nil {
				return writeErr
			}
			offset += int64(n)
			downloaded.Add(int64(n))
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if offset != end+1 {
		return fmt.Errorf("expected %d bytes, received %d: %w", end-start+1, offset-start, io.ErrUnexpectedEOF)
	}
	return nil
}

// extractWorlds reads a tar.gz archive from r and extracts only the world
// directories listed in worlds into outputDir.
func extractWorlds(r io.Reader, outputDir string, worlds []string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("creating gzip reader: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)

	// Build a set for quick lookup of world prefixes.
	worldSet := make(map[string]bool, len(worlds))
	for _, w := range worlds {
		worldSet[w] = true
	}

	extracted := make(map[string]int)

	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("reading tar entry: %w", err)
		}

		// Determine which world this entry belongs to.
		matchedWorld := matchWorld(header.Name, worldSet)
		if matchedWorld == "" {
			continue
		}

		targetPath := filepath.Join(outputDir, header.Name)

		// Prevent path traversal.
		if !strings.HasPrefix(filepath.Clean(targetPath), filepath.Clean(outputDir)+string(os.PathSeparator)) {
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return fmt.Errorf("creating directory %s: %w", targetPath, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return fmt.Errorf("creating parent directory for %s: %w", targetPath, err)
			}
			if err := writeFile(targetPath, tr, header.FileInfo().Mode()); err != nil {
				return fmt.Errorf("writing file %s: %w", targetPath, err)
			}
			extracted[matchedWorld]++
		}
	}

	// Tar EOF can precede the gzip checksum and trailer.
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return fmt.Errorf("verifying gzip archive: %w", err)
	}

	// Verify all worlds were found.
	for _, w := range worlds {
		if extracted[w] == 0 {
			fmt.Fprintf(os.Stderr, "  ⚠️  world %q was not found in the backup\n", w)
		} else {
			fmt.Printf("  ✔  extracted %d files for world %q\n", extracted[w], w)
		}
	}

	return nil
}

// matchWorld returns the world name if the tar entry path begins with one of
// the world names followed by a slash, or is the world directory itself.
func matchWorld(entryPath string, worldSet map[string]bool) string {
	// Normalize: remove leading "./" if present.
	clean := strings.TrimPrefix(entryPath, "./")

	// Check each world prefix.
	for w := range worldSet {
		if clean == w || clean == w+"/" || strings.HasPrefix(clean, w+"/") {
			return w
		}
	}
	return ""
}

func writeFile(path string, r io.Reader, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer f.Close()

	// Limit copy size to 10 GB as a safety measure against malformed archives.
	// Use limit+1 so a file of exactly limit bytes is not falsely rejected.
	const limit = 10 << 30 // 10 GB
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("file exceeds maximum allowed size of %d bytes", limit)
	}
	return nil
}

// formatBytes formats a byte count as a human-readable string (e.g. "1.5 GiB").
func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
