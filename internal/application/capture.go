// Package application stores and recovers complete application-owned snapshots.
package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unicode/utf8"
)

// Command is trusted local configuration. No arguments come from the archive.
type Command []string

func (c Command) check() error {
	if len(c) == 0 || !filepath.IsAbs(c[0]) {
		return errors.New("set application.snapshot_command to an absolute executable and optional arguments (legacy exporter settings cannot take snapshots)")
	}
	info, err := os.Stat(c[0])
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return errors.New("snapshot command is not executable")
	}
	return nil
}

func (c Command) Preflight(source, work string) error {
	if err := c.check(); err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil || !info.IsDir() || !filepath.IsAbs(source) {
		return errors.New("absolute source directory required")
	}
	// Don't allow an exporter to recursively include its own output.
	parent, err := filepath.EvalSymlinks(work)
	if err != nil {
		return err
	}
	for {
		current, err := os.Stat(parent)
		if err != nil {
			return err
		}
		if os.SameFile(current, info) {
			return errors.New("staging must be outside the application source")
		}
		if filepath.Dir(parent) == parent {
			return nil
		}
		parent = filepath.Dir(parent)
	}
}

type responseBuffer struct{ buf bytes.Buffer }

func (b *responseBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > 64<<20 {
		return 0, errors.New("snapshot inventory exceeds 64 MiB")
	}
	return b.buf.Write(p)
}

// run isolates scratch files and keeps the caller's secrets out of the child
// environment. Never include application output in unattended logs.
func (c Command) run(ctx context.Context, action, source, dest string) (inventory, error) {
	var result inventory
	if err := c.check(); err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp("", "baxter-command-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	args := append([]string(nil), c[1:]...)
	args = append(args, action, "--data", source)
	if dest != "" {
		args = append(args, "--destination", dest)
	}
	cmd := exec.CommandContext(ctx, c[0], args...)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}
	cmd.WaitDelay = 5 * time.Second
	var out responseBuffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return result, fmt.Errorf("application %s failed: %w", action, err)
	}
	data := out.buf.Bytes()
	if !utf8.Valid(data) || json.Unmarshal(data, &result) != nil {
		return result, fmt.Errorf("invalid application %s response", action)
	}
	if dest == "" {
		dest = source
	}
	return result, result.verify(ctx, dest)
}
