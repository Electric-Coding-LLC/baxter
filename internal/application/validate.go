package application

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type fileRecord struct {
	Path   string
	Digest string
	Length int64
}

type inventoryRecord struct {
	Version             int
	StoreID             string
	AuthorityGeneration string
	Format              int64
	OperationalWrites   int64
	Files               struct {
		Version int
		Files   []fileRecord
	}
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

// Validate treats a backup as one indivisible set, both on capture and after
// recovery. Never open a restored database as a live workspace.
func Validate(ctx context.Context, dir string) (string, error) { return validate(ctx, dir, nil) }

func validate(ctx context.Context, dir string, hashes map[string]string) (string, error) {
	actual := map[string]fileRecord{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("unexpected link or special file in export")
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}

		if strings.HasPrefix(rel, dbName+"-") {
			return errors.New("unexpected SQLite sidecar in export")
		}
		sum, err := digest(path)
		if err != nil {
			return err
		}
		if hashes != nil {
			hashes[rel] = sum
		}
		if rel == InventoryName {
			return nil
		}
		actual[rel] = fileRecord{Path: rel, Length: info.Size(), Digest: sum}
		return nil
	})
	if err != nil {
		return "", err
	}
	var m inventoryRecord
	var authority struct {
		Version             int
		StoreID, Generation string
	}
	for name, v := range map[string]any{InventoryName: &m, "authority.json": &authority} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		if err := json.Unmarshal(data, v); err != nil {
			return "", err
		}
	}
	if m.Version != 1 || m.Files.Version != 1 || m.Format < 1 || m.OperationalWrites < 0 || m.StoreID == "" || m.AuthorityGeneration == "" ||
		authority.Version != 1 || authority.StoreID != m.StoreID || authority.Generation != m.AuthorityGeneration ||
		actual[dbName].Length == 0 || len(actual) != len(m.Files.Files) {
		return "", errors.New("invalid or incomplete application inventory")
	}
	for _, entry := range m.Files.Files {
		if found, ok := actual[entry.Path]; !ok || found != entry {
			return "", errors.New("application inventory mismatch")
		}
		delete(actual, entry.Path)
	}
	// immutable is safe only on the sealed export, never on the live database.
	result, err := sqlite(ctx, dir, "file:"+dbName+"?immutable=1",
		"PRAGMA trusted_schema=OFF; PRAGMA integrity_check; PRAGMA foreign_key_check; PRAGMA user_version; SELECT store_id,authority_generation,operational_writes FROM store_metadata WHERE singleton=1;")
	if err != nil {
		return "", err
	}
	expected := fmt.Sprintf("ok\n%d\n%s|%s|%d", m.Format, m.StoreID, m.AuthorityGeneration, m.OperationalWrites)
	if !strings.EqualFold(result, expected) {
		return "", errors.New("database integrity or identity mismatch")
	}
	return m.StoreID, nil
}
