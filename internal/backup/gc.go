package backup

import (
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"

	"baxter/internal/recovery"
	"baxter/internal/storage"
)

type GCOptions struct {
	LatestManifestPath string
	SnapshotDir        string
	Store              storage.ObjectStore
	DryRun             bool
	Policy             SnapshotPrunePolicy
	BackupSetID        string
	Passphrase         func() (string, error)
}

type GCResult struct {
	SourceManifests   int
	ReferencedObjects int
	ExistingObjects   int
	RetainedObjects   int
	CandidateDeletes  int
	DeletedObjects    int
	PrunedSnapshots   int
	DryRun            bool
	Skipped           bool
}

// Plan the entire operation before pruning anything. A local retention policy
// cannot expire another machine's snapshots in the object store.
func GarbageCollectObjects(opts GCOptions) (GCResult, error) {
	if strings.TrimSpace(opts.LatestManifestPath) == "" {
		return GCResult{}, fmt.Errorf("latest manifest path is required")
	}
	if strings.TrimSpace(opts.SnapshotDir) == "" {
		return GCResult{}, fmt.Errorf("snapshot directory is required")
	}
	if opts.Store == nil {
		return GCResult{}, fmt.Errorf("object store is required")
	}

	keys, err := opts.Store.ListKeys()
	if err != nil {
		return GCResult{}, fmt.Errorf("list object keys: %w", err)
	}
	snapshots, err := ListSnapshotManifests(opts.SnapshotDir)
	if err != nil {
		return GCResult{}, fmt.Errorf("list snapshots: %w", err)
	}
	expired := snapshotPruneCandidates(snapshots, opts.Policy)
	removed := make(map[string]bool, len(expired))
	for _, s := range expired {
		removed[s.ID] = true
	}

	reachable := make(map[string]struct{})
	result := GCResult{DryRun: opts.DryRun}
	if _, err := os.Stat(opts.LatestManifestPath); err == nil {
		m, err := LoadManifest(opts.LatestManifestPath)
		if err != nil {
			return GCResult{}, fmt.Errorf("load latest manifest: %w", err)
		}
		addManifestObjectKeys(reachable, m)
		result.SourceManifests++
	} else if !os.IsNotExist(err) {
		return GCResult{}, fmt.Errorf("stat latest manifest: %w", err)
	}

	for _, s := range snapshots {
		if removed[s.ID] {
			continue
		}
		m, err := LoadManifest(s.Path)
		if err != nil {
			return GCResult{}, fmt.Errorf("load snapshot %s: %w", s.ID, err)
		}
		addManifestObjectKeys(reachable, m)
		result.SourceManifests++
	}
	data := FilterDataObjectKeys(keys)
	result.ExistingObjects = len(data)
	if result.SourceManifests == 0 {
		result.Skipped = true
		result.RetainedObjects = len(data)
		return result, nil
	}

	count, err := addStoredReferences(opts, keys, reachable)
	if err != nil {
		return GCResult{}, fmt.Errorf("refusing garbage collection: %w", err)
	}
	result.SourceManifests += count
	result.ReferencedObjects = len(reachable)
	result.PrunedSnapshots = len(expired)
	var deletes []string
	for _, key := range data {
		if _, used := reachable[key]; !used && isBackupDataKey(key) {
			deletes = append(deletes, key)
		}
	}
	result.CandidateDeletes = len(deletes)
	result.RetainedObjects = len(data) - len(deletes)
	if opts.DryRun || len(deletes)+len(expired) == 0 {
		return result, nil
	}

	// Another backup may have published a snapshot during the inventory.
	current, err := opts.Store.ListKeys()
	if err != nil {
		return GCResult{}, fmt.Errorf("recheck object keys: %w", err)
	}
	slices.Sort(current)
	slices.Sort(keys)
	if !slices.Equal(keys, current) {
		return GCResult{}, fmt.Errorf("object store changed during garbage collection; retry when backups are idle")
	}
	for _, s := range expired {
		if err := os.Remove(s.Path); err != nil && !os.IsNotExist(err) {
			return result, err
		}
	}
	for _, key := range deletes {
		if err := opts.Store.DeleteObject(key); err != nil {
			return result, fmt.Errorf("delete object %s: %w", key, err)
		}
		result.DeletedObjects++
	}
	return result, nil
}

// Read stored manifests directly, without changing the caller's recovery cache.
// Never infer the complete history from the latest snapshot or local files.
func addStoredReferences(opts GCOptions, keys []string, reachable map[string]struct{}) (int, error) {
	var ids []string
	hasMetadata := false
	for _, key := range keys {
		if key == recovery.MetadataObjectKey() {
			hasMetadata = true
		}
		if strings.HasPrefix(key, remoteSnapshotManifestPrefix) {
			id, ok := RemoteSnapshotManifestIDFromObjectKey(key)
			if !ok {
				return 0, fmt.Errorf("invalid snapshot key %q", key)
			}
			ids = append(ids, id)
		}
	}
	if !hasMetadata && len(ids) == 0 && (opts.BackupSetID == "" || opts.BackupSetID == "local") {
		// Pre-recovery local stores have only local manifests.
		return 0, nil
	}
	metadata, err := recovery.ReadMetadata(opts.Store)
	if err != nil {
		return 0, err
	}
	if opts.BackupSetID == "" || metadata.BackupSetID != opts.BackupSetID {
		return 0, fmt.Errorf("recovery metadata backup set mismatch")
	}
	if !slices.Contains(ids, metadata.LatestSnapshotID) {
		return 0, fmt.Errorf("latest snapshot missing from object listing")
	}
	if opts.Passphrase == nil {
		return 0, fmt.Errorf("passphrase resolver is required")
	}
	passphrase, err := opts.Passphrase()
	if err != nil {
		return 0, err
	}
	keySet, err := recovery.KeySetFromMetadata(metadata, passphrase)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		manifest, err := ReadEncryptedSnapshotManifest(opts.Store, id, keySet.Candidates)
		if err != nil {
			return 0, fmt.Errorf("read stored snapshot %q: %w", id, err)
		}
		addManifestObjectKeys(reachable, manifest)
	}
	return len(ids), nil
}

func isBackupDataKey(key string) bool {
	hash, ok := strings.CutSuffix(strings.TrimPrefix(key, contentObjectKeyPrefix), ".enc")
	if !ok || len(hash) != 64 || strings.ToLower(hash) != hash {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

func addManifestObjectKeys(target map[string]struct{}, m *Manifest) {
	for _, entry := range m.Entries {
		if key := ResolveObjectKey(entry); key != "" {
			target[key] = struct{}{}
		}
	}
}
