package application

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"baxter/internal/backup"
	"baxter/internal/config"
	"baxter/internal/crypto"
	"baxter/internal/recovery"
	"baxter/internal/storage"
)

// Application repositories never share keys or retention with file backups.
type Repository struct {
	Store   storage.ObjectStore
	SetID   string
	keys    recovery.KeySet
	Latest  string
	Command Command
}

func Open(store storage.ObjectStore, setID, pass string, create bool) (*Repository, error) {
	r := &Repository{Store: store, SetID: "application-v1:" + setID}
	opts := recovery.ResolveKeySetOptions{Store: store, BackupSetID: r.SetID, Passphrase: pass}
	newRepository := false
	if create {
		opts.ReadOrCreateKDFSalt = crypto.NewKDFSalt
		opts.ValidateKeyCreation = func(old *recovery.Metadata) error {
			if old != nil {
				return errors.New("wrapped recovery key required")
			}
			list, err := store.ListKeys()
			if err != nil {
				return err
			}
			newRepository = true
			if len(list) > 0 {
				return errors.New("nonempty repository has no recovery metadata")
			}
			return nil
		}
	}
	keys, err := recovery.ResolveKeySet(opts)
	if err != nil {
		return nil, err
	}
	r.keys = keys
	meta, err := recovery.ReadMetadata(store)
	if newRepository && errors.Is(err, recovery.ErrMetadataNotFound) {
		// If the metadata disappeared after key resolution, never recreate it.
		list, err := store.ListKeys()
		if err != nil {
			return nil, err
		}
		if len(list) != 0 {
			return nil, errors.New("recovery metadata disappeared")
		}
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if !r.matches(meta) {
		return nil, errors.New("repository identity changed")
	}
	r.Latest = meta.LatestSnapshotID
	return r, nil
}

func (r *Repository) matches(m recovery.Metadata) bool {
	return m.BackupSetID == r.SetID && m.HasWrappedMasterKey() && m.WrappedMasterKey == hex.EncodeToString(r.keys.WrappedMasterKey) && m.KDF.SaltHex == hex.EncodeToString(r.keys.KDFSalt)
}

func (r *Repository) manifest(id string) (*backup.Manifest, error) {
	if id == "" || !filepath.IsLocal(id) || filepath.Base(id) != id {
		return nil, errors.New("invalid or absent application snapshot")
	}
	m, err := backup.ReadEncryptedSnapshotManifest(r.Store, id, r.keys.Candidates)
	if err != nil {
		return nil, err
	}
	if m.ApplicationID == "" || backup.SnapshotID(m.CreatedAt) != id {
		return nil, errors.New("wrong snapshot identity")
	}
	seen := map[string]bool{}
	for _, e := range m.Entries {
		if !filepath.IsLocal(e.Path) || filepath.Clean(e.Path) != e.Path || e.Path == "." || seen[e.Path] || !e.HasStoredContent() || !e.Mode.IsRegular() ||
			len(e.SHA256) != 64 || e.ObjectKey != backup.ObjectKeyForContentSHA256(e.SHA256) {
			return nil, errors.New("invalid application manifest entry")
		}
		if _, err := hex.DecodeString(e.SHA256); err != nil {
			return nil, err
		}
		seen[e.Path] = true
	}
	if len(seen) == 0 {
		return nil, errors.New("incomplete snapshot")
	}
	return m, nil
}

func (r *Repository) Backup(ctx context.Context, source, work string) (backup.RunResult, error) {
	var empty backup.RunResult
	if err := r.Command.Preflight(source, work); err != nil {
		return empty, err
	}
	export := filepath.Join(work, "export")
	m, err := r.Command.run(ctx, "snapshot", source, export)
	if err != nil {
		return empty, err
	}
	id := m.ApplicationID
	hashes := make(map[string]string, len(m.Files))
	for _, f := range m.Files {
		hashes[f.Path] = f.Digest
	}
	manifestPath := filepath.Join(work, "previous.json")
	if r.Latest != "" {
		prev, err := r.manifest(r.Latest)
		if err != nil {
			return empty, err
		}
		if prev.ApplicationID != id {
			return empty, errors.New("repository belongs to another workspace")
		}
		// Stage only authenticated, still-present references for deduplication.
		list, err := r.Store.ListKeys()
		if err != nil {
			return empty, err
		}
		present := map[string]bool{}
		for _, key := range list {
			present[key] = true
		}
		entries := prev.Entries[:0]
		for _, e := range prev.Entries {
			if present[e.ObjectKey] {
				e.Path = filepath.Join(export, e.Path)
				entries = append(entries, e)
			}
		}
		prev.Entries = entries
		if err := backup.SaveManifest(manifestPath, prev); err != nil {
			return empty, err
		}
	}
	cfg := config.DefaultConfig()
	cfg.BackupRoots = []string{export}
	result, err := backup.Run(cfg, backup.RunOptions{
		ManifestPath:     manifestPath,
		SnapshotDir:      filepath.Join(work, "history"),
		ApplicationID:    id,
		ApplicationFiles: hashes,
		EncryptionKey:    r.keys.Primary,
		KDFSalt:          r.keys.KDFSalt,
		WrappedMasterKey: r.keys.WrappedMasterKey,
		BackupSetID:      r.SetID,
		Store:            r.Store,
	})
	if err != nil {
		return empty, err
	}
	meta, err := recovery.ReadMetadata(r.Store)
	if err != nil {
		return empty, err
	}
	if !r.matches(meta) || meta.LatestSnapshotID == r.Latest {
		return empty, errors.New("publication failed")
	}
	r.Latest = meta.LatestSnapshotID
	persisted, err := r.manifest(r.Latest)
	if err != nil {
		return empty, err
	}
	if persisted.ApplicationID != id || len(persisted.Entries) != result.Total {
		return empty, errors.New("published snapshot mismatch")
	}
	return result, nil
}

func (r *Repository) Verify(id string) error {
	m, err := r.manifest(id)
	if err != nil {
		return err
	}
	result, err := backup.VerifyManifestEntriesWithKeys(m.Entries, r.keys.Candidates, r.Store)
	if err != nil {
		return err
	}
	if result.HasFailures() || result.OK != len(m.Entries) {
		return errors.New("stored content failed verification")
	}
	return nil
}

// Restore publishes only inside a newly-created private destination. No path
// from a snapshot is ever interpreted relative to the live workspace.
func (r *Repository) Restore(ctx context.Context, id, destination string) error {
	if !filepath.IsAbs(destination) || strings.TrimSpace(destination) == "" {
		return errors.New("absolute, new restore destination required")
	}
	m, err := r.manifest(id)
	if err != nil {
		return err
	}
	if err := os.Mkdir(destination, 0700); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(destination, ".pending-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	for _, e := range m.Entries {
		data, err := r.Store.GetObject(e.ObjectKey)
		if err != nil {
			return err
		}
		plain, err := crypto.DecryptBytesWithAnyKey(r.keys.Candidates, data)
		if err != nil {
			return err
		}
		if err := backup.VerifyEntryContent(e, plain); err != nil {
			return err
		}
		path := filepath.Join(temp, e.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(plain)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if len(r.Command) != 0 {
		checked, err := r.Command.run(ctx, "validate-snapshot", temp, "")
		if err != nil {
			return fmt.Errorf("recovered export: %w", err)
		}
		if checked.ApplicationID != m.ApplicationID || len(checked.Files) != len(m.Entries) {
			return errors.New("recovered export identity or file count mismatch")
		}
		expected := make(map[string]string, len(m.Entries))
		for _, e := range m.Entries {
			expected[e.Path] = e.SHA256
		}
		for _, f := range checked.Files {
			if expected[f.Path] != f.Digest {
				return errors.New("validator changed recovered content")
			}
		}
	}
	return os.Rename(temp, filepath.Join(destination, "export"))
}

// PrepareWorkspace leaves the recovered export intact, even if preparation fails.
func (r *Repository) PrepareWorkspace(ctx context.Context, id, destination string) error {
	m, err := r.manifest(id)
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp(destination, ".prepare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	pending := filepath.Join(temp, "workspace")
	checked, err := r.Command.run(ctx, "prepare-workspace", filepath.Join(destination, "export"), pending)
	if err != nil {
		return err
	}
	if checked.ApplicationID != m.ApplicationID {
		return errors.New("prepared workspace identity mismatch")
	}
	return os.Rename(pending, filepath.Join(destination, "workspace"))
}
