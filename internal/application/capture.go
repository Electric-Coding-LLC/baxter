// Package application builds and checks isolated application recovery exports.
package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const dbName = "workspace.sqlite"
const InventoryName = "backup-manifest.json"

var errChanged = errors.New("workspace changed during capture")

// Capture runs the app's maintenance command only against an isolated copy.
// The live owner keeps its lock. A second inventory brackets both file copying
// and SQLite's online backup, including commits in the write-ahead log.
func Capture(ctx context.Context, source, executable, work string) (string, error) {
	if !filepath.IsAbs(source) || !filepath.IsAbs(executable) {
		return "", errors.New("absolute source and exporter paths required")
	}
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", err
	}
	work, err = filepath.EvalSymlinks(work)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(source, work); err != nil || rel == "." || filepath.IsLocal(rel) {
		return "", errors.New("staging must be outside the application data")
	}
	for attempt := 0; attempt < 3; attempt++ {
		tmp, err := os.MkdirTemp(work, "capture-")
		if err != nil {
			return "", err
		}
		staged := filepath.Join(tmp, "data")
		if err = stage(ctx, source, staged); err != nil {
			if !errors.Is(err, errChanged) && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		out := filepath.Join(tmp, "export")
		cmd := exec.CommandContext(ctx, executable, "--storage-maintenance", "backup", "--data", staged, "--destination", out)
		cmd.Dir = tmp
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + tmp, "TMPDIR=" + tmp}
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("application export failed: %w", err)
		}
		return out, nil
	}
	return "", errChanged
}

type inventory map[string]fs.FileInfo

func scan(root string) (inventory, error) {
	items := inventory{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "control" || strings.HasPrefix(d.Name(), ".write-") || strings.HasPrefix(d.Name(), ".copy-") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == dbName+"-shm" || rel == dbName+".owner" || rel == "chat-search.sqlite" || strings.HasPrefix(rel, "chat-search.sqlite-") || rel == "chat-search.sqlite.owner" {
			return nil
		}
		if rel == InventoryName {
			return errors.New("refusing to capture an existing export as a live workspace")
		}
		if rel == dbName+"-journal" {
			return errChanged
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New("unsupported link or special file in workspace")
		}
		items[rel] = info
		return nil
	})
	return items, err
}

func sameFile(a, b fs.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
}

func stage(ctx context.Context, source, target string) error {
	before, err := scan(source)
	if err != nil {
		return err
	}
	for _, name := range []string{dbName, "authority.json"} {
		if before[name] == nil || !before[name].Mode().IsRegular() {
			return errors.New("workspace database and authority record required")
		}
	}
	if err := os.Mkdir(target, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, info := range before {
		if err := ctx.Err(); err != nil {
			return err
		}
		if info.IsDir() || name == dbName || name == dbName+"-wal" {
			continue
		}
		if err := copyRegular(root, name, info, filepath.Join(target, name)); err != nil {
			return err
		}
	}
	if _, err := sqlite(ctx, target, filepath.Join(source, dbName), ".backup main "+dbName); err != nil {
		return err
	}
	after, err := scan(source)
	if err != nil {
		return err
	}
	if len(before) != len(after) {
		return errChanged
	}
	for name, info := range before {
		if !sameFile(info, after[name]) {
			return errChanged
		}
	}
	return nil
}

func copyRegular(root *os.Root, name string, info fs.FileInfo, dest string) error {
	input, err := root.Open(name)
	if err != nil {
		return err
	}
	defer input.Close()
	if current, err := input.Stat(); err != nil || !sameFile(info, current) {
		return errChanged
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	output, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(output, input)
	closeErr := output.Close()
	if err != nil {
		return err
	}
	if n != info.Size() {
		return errChanged
	}
	return closeErr
}

func sqlite(ctx context.Context, dir, db, query string) (string, error) {
	// Disable user startup files and shell extensions. Only fixed queries and
	// a constant .backup target are used; paths are separate arguments.
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-batch", "-bail", "-init", "/dev/null", "-readonly", db, ".timeout 3000", query)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("SQLite operation failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
