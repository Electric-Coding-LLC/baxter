package backup

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"baxter/internal/config"
	"baxter/internal/recovery"
	"baxter/internal/storage"
)

const defaultUploadMaxAttempts = 3
const defaultUploadConcurrency = 4

type ProgressUpdate struct {
	Uploaded int
	Total    int
	Path     string
}

type RunOptions struct {
	// A sealed export must survive the scan and upload without omissions.
	ApplicationID      string
	ApplicationFiles   map[string]string
	ManifestPath       string
	SnapshotDir        string
	SnapshotRetention  int
	SnapshotMaxAgeDays int
	SnapshotPruneNow   time.Time
	UploadMaxAttempts  int
	UploadConcurrency  int
	EncryptionKey      []byte
	KDFSalt            []byte
	WrappedMasterKey   []byte
	BackupSetID        string
	Store              storage.ObjectStore
	Progress           func(ProgressUpdate)
}

type RunResult struct {
	Uploaded int
	Removed  int
	Total    int
	Skipped  []SkippedFile
}

func Run(cfg *config.Config, opts RunOptions) (RunResult, error) {
	if cfg == nil {
		return RunResult{}, fmt.Errorf("config is required")
	}
	if len(cfg.BackupRoots) == 0 {
		return RunResult{}, fmt.Errorf("no backup_roots configured")
	}
	if opts.ManifestPath == "" {
		return RunResult{}, fmt.Errorf("manifest path is required")
	}
	if opts.Store == nil {
		return RunResult{}, fmt.Errorf("object store is required")
	}
	if opts.SnapshotDir == "" {
		return RunResult{}, fmt.Errorf("snapshot directory is required")
	}
	if len(opts.EncryptionKey) == 0 {
		return RunResult{}, fmt.Errorf("encryption key is required")
	}
	if len(opts.KDFSalt) == 0 {
		return RunResult{}, fmt.Errorf("kdf salt is required")
	}
	if opts.BackupSetID == "" {
		return RunResult{}, fmt.Errorf("backup set id is required")
	}

	previous, err := LoadManifest(opts.ManifestPath)
	if err != nil {
		return RunResult{}, fmt.Errorf("load manifest: %w", err)
	}

	buildOpts := BuildOptions{
		IncludeAll:   opts.ApplicationID != "",
		ExcludePaths: cfg.ExcludePaths,
		ExcludeGlobs: cfg.ExcludeGlobs,
	}
	current, skipped, err := ScanManifest(cfg.BackupRoots, buildOpts)
	if err != nil {
		return RunResult{}, fmt.Errorf("build manifest: %w", err)
	}
	if opts.ApplicationID != "" {
		if len(skipped) != 0 || len(current.Entries) == 0 || len(current.Entries) != len(opts.ApplicationFiles) || len(cfg.BackupRoots) != 1 {
			return RunResult{}, fmt.Errorf("incomplete application scan")
		}
		for _, entry := range current.Entries {
			rel, err := filepath.Rel(cfg.BackupRoots[0], entry.Path)
			if err != nil || !entry.HasStoredContent() || opts.ApplicationFiles[rel] != entry.SHA256 {
				return RunResult{}, fmt.Errorf("unsealed file in application export")
			}
		}
		current.ApplicationID = opts.ApplicationID
	}
	carryForwardSkipped(previous, current, skipped, buildOpts)
	AssignObjectKeys(previous, current)

	// Persist a new wrapped key before the first data upload. A retry after
	// an interrupted first run must be able to reuse that exact key.
	if len(opts.WrappedMasterKey) > 0 {
		if err := writeRecoveryMetadata(opts, "", current.CreatedAt); err != nil {
			return RunResult{}, err
		}
	}
	plan := PlanChanges(previous, current)
	pending := entriesMissingStoredContent(previous, plan.NewOrChanged)
	outcome, err := uploadChangedEntries(pending, opts)
	if err != nil {
		return RunResult{}, err
	}
	if err := validateManifestRoots(cfg.BackupRoots, buildOpts); err != nil {
		return RunResult{}, err
	}
	if opts.ApplicationID != "" && outcome.changesManifest() {
		return RunResult{}, fmt.Errorf("application export changed during upload")
	}
	if outcome.changesManifest() {
		outcome.applyTo(previous, current)
		plan = PlanChanges(previous, current)
	}
	skipped = sortedSkippedFiles(append(skipped, outcome.skipped...))

	if opts.ApplicationID != "" {
		checked, err := VerifyManifestEntries(pending, opts.EncryptionKey, opts.Store)
		if err != nil || checked.OK != len(pending) {
			return RunResult{}, fmt.Errorf("uploaded content failed read-back verification")
		}
		for i, entry := range current.Entries {
			rel, err := filepath.Rel(cfg.BackupRoots[0], entry.Path)
			if err != nil || !filepath.IsLocal(rel) || rel == "." {
				return RunResult{}, fmt.Errorf("invalid export path")
			}
			current.Entries[i].Path = rel
		}
	}
	snapshot, err := ReserveSnapshotManifest(opts.SnapshotDir, current)
	if err != nil {
		return RunResult{}, fmt.Errorf("reserve snapshot manifest: %w", err)
	}
	if err := WriteEncryptedSnapshotManifest(opts.Store, snapshot.ID, current, opts.EncryptionKey); err != nil {
		return RunResult{}, err
	}
	if opts.ApplicationID != "" {
		stored, err := ReadEncryptedSnapshotManifest(opts.Store, snapshot.ID, [][]byte{opts.EncryptionKey})
		if err != nil || stored.ApplicationID != current.ApplicationID || !stored.CreatedAt.Equal(current.CreatedAt) || len(stored.Entries) != len(current.Entries) {
			return RunResult{}, fmt.Errorf("application manifest failed read-back verification")
		}
	}
	if err := writeRecoveryMetadata(opts, snapshot.ID, current.CreatedAt); err != nil {
		return RunResult{}, err
	}
	if err := SaveManifest(opts.ManifestPath, current); err != nil {
		return RunResult{}, fmt.Errorf("save manifest: %w", err)
	}
	if err := SaveSnapshotManifestAt(snapshot, current); err != nil {
		return RunResult{}, fmt.Errorf("save snapshot manifest: %w", err)
	}
	if _, err := PruneSnapshotManifestsWithPolicy(opts.SnapshotDir, SnapshotPrunePolicy{
		Retain:     opts.SnapshotRetention,
		MaxAgeDays: opts.SnapshotMaxAgeDays,
		Now:        opts.SnapshotPruneNow,
	}); err != nil {
		return RunResult{}, fmt.Errorf("prune snapshot manifests: %w", err)
	}

	return RunResult{
		Uploaded: outcome.stored,
		Removed:  len(plan.RemovedPaths),
		Total:    len(current.Entries),
		Skipped:  skipped,
	}, nil
}

func (o RunOptions) effectiveUploadMaxAttempts() int {
	if o.UploadMaxAttempts <= 0 {
		return defaultUploadMaxAttempts
	}
	return o.UploadMaxAttempts
}

func (o RunOptions) effectiveUploadConcurrency() int {
	if o.UploadConcurrency <= 0 {
		return defaultUploadConcurrency
	}
	return o.UploadConcurrency
}

// entriesMissingStoredContent drops entries whose content-addressed object the
// previous manifest already references, so renamed or copied files are not
// uploaded again.
func entriesMissingStoredContent(previous *Manifest, entries []ManifestEntry) []ManifestEntry {
	stored := make(map[string]struct{})
	if previous != nil {
		for _, entry := range previous.Entries {
			if !entry.HasStoredContent() {
				continue
			}
			if key := ResolveObjectKey(entry); strings.HasPrefix(key, contentObjectKeyPrefix) {
				stored[key] = struct{}{}
			}
		}
	}

	missing := make([]ManifestEntry, 0, len(entries))
	for _, entry := range entries {
		if _, ok := stored[entry.ObjectKey]; ok {
			continue
		}
		missing = append(missing, entry)
	}
	return missing
}

func writeRecoveryMetadata(opts RunOptions, latestSnapshotID string, now time.Time) error {
	metadata, err := recovery.ReadMetadata(opts.Store)
	switch {
	case err == nil:
		if strings.TrimSpace(metadata.BackupSetID) != strings.TrimSpace(opts.BackupSetID) {
			return fmt.Errorf("recovery metadata backup set mismatch: got %q want %q", metadata.BackupSetID, opts.BackupSetID)
		}
		if metadata.KDF.SaltHex != hex.EncodeToString(opts.KDFSalt) {
			return fmt.Errorf("recovery metadata kdf salt mismatch")
		}
		if len(opts.WrappedMasterKey) > 0 {
			if existing, err := metadata.WrappedMasterKeyBytes(); err != nil {
				return err
			} else if len(existing) > 0 && !bytes.Equal(existing, opts.WrappedMasterKey) {
				return fmt.Errorf("recovery metadata wrapped master key mismatch")
			}
			if latestSnapshotID == "" && metadata.HasWrappedMasterKey() {
				return nil
			}
			metadata.WrappedMasterKey = hex.EncodeToString(opts.WrappedMasterKey)
		}
		if latestSnapshotID != "" {
			metadata.LatestSnapshotID = latestSnapshotID
		}
		metadata.UpdatedAt = now.UTC()
	case errors.Is(err, recovery.ErrMetadataNotFound):
		if latestSnapshotID != "" && len(opts.WrappedMasterKey) > 0 {
			return fmt.Errorf("recovery metadata disappeared during backup: %w", err)
		}
		metadata, err = recovery.NewMetadata(opts.BackupSetID, opts.KDFSalt, latestSnapshotID, opts.WrappedMasterKey, now)
		if err != nil {
			return fmt.Errorf("build recovery metadata: %w", err)
		}
		if latestSnapshotID == "" {
			return recovery.CreateMetadata(opts.Store, metadata)
		}
	default:
		return fmt.Errorf("read recovery metadata: %w", err)
	}

	if err := recovery.WriteMetadata(opts.Store, metadata); err != nil {
		return fmt.Errorf("write recovery metadata: %w", err)
	}
	return nil
}
