package bluemap

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/EfinaServer/bluemap-action/internal/mapcheck"
)

// RenderOptions uses the same selection and checked maps as the preflight.
type RenderOptions struct {
	MinecraftVersion string
	Force            bool
	Input            mapcheck.Input
	Maps             []mapcheck.Map
}

func renderArgs(mc string, force bool, ids []string) []string {
	args := []string{"-v", mc, "-r"}
	if force {
		args = append(args, "-f")
		if len(ids) > 0 {
			args = append(args, "-m", strings.Join(ids, ","))
		}
	}
	return args
}

// Render runs the CLI and stops it if a map fails to load.
func Render(ctx context.Context, jarPath string, opts RenderOptions) (time.Duration, []string, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := renderArgs(opts.MinecraftVersion, opts.Force, opts.Input.OnlyMaps)
	cmd := exec.CommandContext(runCtx, "java", append([]string{"-jar", jarPath}, args...)...)
	cmd.Dir = opts.Input.ServerDir
	cmd.Env = childEnv(cmd.Environ())
	// Allow the shutdown hook to save state before os/exec kills Java.
	// Windows does not support sending os.Interrupt to a process.
	if runtime.GOOS != "windows" {
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	}
	cmd.WaitDelay = 10 * time.Second
	m := newMonitor(opts, cancel)
	out, stderr := m.stream(os.Stdout), m.stream(os.Stderr)
	cmd.Stdout, cmd.Stderr = out, stderr

	fmt.Printf("  executing: java -jar %s %s\n", jarPath, strings.Join(args, " "))
	fmt.Printf("  working dir: %s\n\n", cmd.Dir)
	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start)
	out.finish()
	stderr.finish()
	warnings, problem := m.result()
	if problem != nil {
		return elapsed, warnings, problem
	}
	if ctx.Err() != nil {
		return elapsed, warnings, ctx.Err()
	}
	if err != nil {
		return elapsed, warnings, fmt.Errorf("BlueMap render failed: %w", err)
	}
	fmt.Printf("\n  ✔  BlueMap render completed in %s\n", elapsed.Round(time.Second))
	return elapsed, warnings, nil
}
