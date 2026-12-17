package application

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type inventory struct {
	Version       int    `json:"version"`
	ApplicationID string `json:"applicationID"`
	Files         []struct {
		Path   string `json:"path"`
		Digest string `json:"digest"`
		Length *int64 `json:"length"`
	} `json:"files"`
}

func digest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Match the entire tree, including hidden files, without following links.
func (m inventory) verify(ctx context.Context, dir string) error {
	if m.Version != 1 || strings.TrimSpace(m.ApplicationID) == "" || len(m.Files) == 0 {
		return errors.New("invalid or empty application inventory")
	}
	expected := make(map[string]int, len(m.Files))
	for i, f := range m.Files {
		if !fs.ValidPath(f.Path) || f.Path == "." || f.Length == nil || *f.Length < 0 {
			return errors.New("invalid application inventory entry")
		}
		if _, exists := expected[f.Path]; exists {
			return errors.New("duplicate application inventory entry")
		}
		expected[f.Path] = i
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		index, ok := expected[rel]
		if !info.Mode().IsRegular() || !ok || *m.Files[index].Length != info.Size() {
			return errors.New("unexpected file, link or size in export")
		}
		sum, err := digest(path)
		if err != nil {
			return err
		}
		if sum != m.Files[index].Digest {
			return errors.New("application inventory digest mismatch")
		}
		delete(expected, rel)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return errors.New("incomplete export")
	}
	return nil
}
