package storage

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type LocalClient struct {
	rootDir string
}

func NewLocalClient(rootDir string) *LocalClient {
	return &LocalClient{rootDir: rootDir}
}

func (c *LocalClient) PutObject(key string, data []byte) error {
	return c.putObject(key, data, false)
}

func (c *LocalClient) CreateObject(key string, data []byte) error {
	return c.putObject(key, data, true)
}

func (c *LocalClient) putObject(key string, data []byte, create bool) error {
	fullPath, err := c.objectPath(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return err
	}
	// Publish only complete files, particularly when replacing recovery.json.
	file, err := os.CreateTemp(filepath.Dir(fullPath), ".baxter-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if create {
		return os.Link(file.Name(), fullPath)
	}
	return os.Rename(file.Name(), fullPath)
}

func (c *LocalClient) GetObject(key string) ([]byte, error) {
	fullPath, err := c.objectPath(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(fullPath)
}

func (c *LocalClient) DeleteObject(key string) error {
	fullPath, pathErr := c.objectPath(key)
	if pathErr != nil {
		return pathErr
	}
	err := os.Remove(fullPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (c *LocalClient) ListKeys() ([]string, error) {
	return c.listKeys("")
}

func (c *LocalClient) ListKeysWithPrefix(prefix string) ([]string, error) {
	return c.listKeys(prefix)
}

func (c *LocalClient) listKeys(prefix string) ([]string, error) {
	if _, err := os.Stat(c.rootDir); err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}

	normalizedPrefix, err := normalizeListKeyPrefix(prefix)
	if err != nil {
		return nil, err
	}

	keys := make([]string, 0)
	err = filepath.WalkDir(c.rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(c.rootDir, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if normalizedPrefix != "" && !strings.HasPrefix(key, normalizedPrefix) {
			return nil
		}
		keys = append(keys, key)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(keys)
	return keys, nil
}

func (c *LocalClient) objectPath(key string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(key))
	if filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, "..") {
		return "", errors.New("invalid key path")
	}
	return filepath.Join(c.rootDir, cleaned), nil
}
