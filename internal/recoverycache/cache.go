package recoverycache

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"baxter/internal/backup"
	"baxter/internal/config"
	"baxter/internal/crypto"
	"baxter/internal/recovery"
	"baxter/internal/state"
	"baxter/internal/storage"
)

type PassphraseResolver func() (string, error)

type HydrateResult struct {
	Manifest   *backup.Manifest
	SnapshotID string
}

func HydrateLatest(cfg *config.Config, store storage.ObjectStore, resolvePassphrase PassphraseResolver) (HydrateResult, error) {
	metadata, err := readVerifiedMetadata(cfg, store)
	if err != nil {
		return HydrateResult{}, err
	}
	return hydrateRemoteCacheWithFullHistory(store, metadata, resolvePassphrase)
}

func LoadManifest(cfg *config.Config, store storage.ObjectStore, selector string, resolvePassphrase PassphraseResolver) (*backup.Manifest, error) {
	manifestPath, snapshotDir, err := cachePaths()
	if err != nil {
		return nil, err
	}
	latestManifestPresent := fileExists(manifestPath)

	localManifest, localErr := backup.LoadManifestForRestore(manifestPath, snapshotDir, selector)
	if localErr == nil && !isLatestSelector(selector) {
		return localManifest, nil
	}

	if localErr == nil {
		remoteManifest, err := refreshLatestIfStale(cfg, store, snapshotDir, latestManifestPresent, resolvePassphrase)
		if err == nil && remoteManifest != nil {
			return remoteManifest, nil
		}
		if !latestManifestPresent {
			return nil, err
		}
		return localManifest, nil
	}

	result, err := hydrateSelector(cfg, store, selector, resolvePassphrase)
	if err == nil {
		return result.Manifest, nil
	}
	return nil, err
}

func hydrateSelector(cfg *config.Config, store storage.ObjectStore, selector string, resolvePassphrase PassphraseResolver) (HydrateResult, error) {
	metadata, err := readVerifiedMetadata(cfg, store)
	if err != nil {
		return HydrateResult{}, err
	}

	trimmed := strings.TrimSpace(selector)
	if isLatestSelector(trimmed) {
		return hydrateRemoteCacheWithMetadata(store, metadata, nil, resolvePassphrase)
	}

	if _, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return hydrateRemoteCacheForAsOf(store, metadata, trimmed, resolvePassphrase)
	}

	manifests, salt, err := remoteSnapshotManifestSet(store, metadata, resolvePassphrase, []string{trimmed})
	if err != nil {
		return HydrateResult{}, err
	}
	if err := writeRecoveryCache(manifests, metadata.LatestSnapshotID, salt); err != nil {
		return HydrateResult{}, err
	}

	selected, ok := manifests[trimmed]
	if !ok || selected == nil {
		return HydrateResult{}, fmt.Errorf("remote snapshot manifest %q not found", trimmed)
	}
	return HydrateResult{
		Manifest:   selected,
		SnapshotID: strings.TrimSpace(metadata.LatestSnapshotID),
	}, nil
}

func refreshLatestIfStale(cfg *config.Config, store storage.ObjectStore, snapshotDir string, latestManifestPresent bool, resolvePassphrase PassphraseResolver) (*backup.Manifest, error) {
	metadata, err := readVerifiedMetadata(cfg, store)
	if err != nil {
		return nil, err
	}
	latestSnapshotID := strings.TrimSpace(metadata.LatestSnapshotID)
	if latestSnapshotID == "" {
		return nil, fmt.Errorf("recovery metadata latest snapshot id is required")
	}

	localLatestSnapshotID, err := latestLocalSnapshotID(snapshotDir)
	if latestManifestPresent && err == nil && localLatestSnapshotID == latestSnapshotID {
		return nil, nil
	}

	result, err := hydrateRemoteCacheWithMetadata(store, metadata, nil, resolvePassphrase)
	if err != nil {
		return nil, err
	}
	return result.Manifest, nil
}

func hydrateRemoteCacheWithMetadata(
	store storage.ObjectStore,
	metadata recovery.Metadata,
	requestedSnapshotIDs []string,
	resolvePassphrase PassphraseResolver,
) (HydrateResult, error) {
	manifests, salt, err := remoteSnapshotManifestSet(store, metadata, resolvePassphrase, requestedSnapshotIDs)
	if err != nil {
		return HydrateResult{}, err
	}

	snapshotID := strings.TrimSpace(metadata.LatestSnapshotID)
	if snapshotID == "" {
		return HydrateResult{}, fmt.Errorf("recovery metadata latest snapshot id is required")
	}

	manifest, ok := manifests[snapshotID]
	if !ok || manifest == nil {
		return HydrateResult{}, fmt.Errorf("remote latest snapshot manifest %q not found", snapshotID)
	}
	if err := writeRecoveryCache(manifests, snapshotID, salt); err != nil {
		return HydrateResult{}, err
	}

	return HydrateResult{
		Manifest:   manifest,
		SnapshotID: snapshotID,
	}, nil
}

func hydrateRemoteCacheForAsOf(
	store storage.ObjectStore,
	metadata recovery.Metadata,
	selector string,
	resolvePassphrase PassphraseResolver,
) (HydrateResult, error) {
	manifests, salt, err := remoteSnapshotManifestHistory(store, metadata, resolvePassphrase)
	if err != nil {
		return HydrateResult{}, err
	}
	if err := writeRecoveryCache(manifests, metadata.LatestSnapshotID, salt); err != nil {
		return HydrateResult{}, err
	}

	manifestPath, snapshotDir, err := cachePaths()
	if err != nil {
		return HydrateResult{}, err
	}
	selected, err := backup.LoadManifestForRestore(manifestPath, snapshotDir, selector)
	if err != nil {
		return HydrateResult{}, err
	}
	return HydrateResult{
		Manifest:   selected,
		SnapshotID: strings.TrimSpace(metadata.LatestSnapshotID),
	}, nil
}

func hydrateRemoteCacheWithFullHistory(
	store storage.ObjectStore,
	metadata recovery.Metadata,
	resolvePassphrase PassphraseResolver,
) (HydrateResult, error) {
	manifests, salt, err := remoteSnapshotManifestHistory(store, metadata, resolvePassphrase)
	if err != nil {
		return HydrateResult{}, err
	}

	snapshotID := strings.TrimSpace(metadata.LatestSnapshotID)
	manifest, ok := manifests[snapshotID]
	if !ok || manifest == nil {
		return HydrateResult{}, fmt.Errorf("remote latest snapshot manifest %q not found", snapshotID)
	}
	if err := writeRecoveryCache(manifests, snapshotID, salt); err != nil {
		return HydrateResult{}, err
	}
	return HydrateResult{
		Manifest:   manifest,
		SnapshotID: snapshotID,
	}, nil
}

func readVerifiedMetadata(cfg *config.Config, store storage.ObjectStore) (recovery.Metadata, error) {
	if cfg == nil {
		return recovery.Metadata{}, fmt.Errorf("config is required")
	}
	if store == nil {
		return recovery.Metadata{}, fmt.Errorf("object store is required")
	}

	metadata, err := recovery.ReadMetadata(store)
	if err != nil {
		return recovery.Metadata{}, fmt.Errorf("read recovery metadata: %w", err)
	}

	expectedBackupSetID := recovery.BackupSetID(cfg)
	if strings.TrimSpace(metadata.BackupSetID) != expectedBackupSetID {
		return recovery.Metadata{}, fmt.Errorf(
			"recovery metadata backup set mismatch: got %q want %q",
			metadata.BackupSetID,
			expectedBackupSetID,
		)
	}
	return metadata, nil
}

func remoteManifestKeys(resolvePassphrase PassphraseResolver, metadata recovery.Metadata) ([][]byte, error) {
	if resolvePassphrase == nil {
		return nil, fmt.Errorf("passphrase resolver is required")
	}
	passphrase, err := resolvePassphrase()
	if err != nil {
		return nil, err
	}
	keySet, err := recovery.KeySetFromMetadata(metadata, passphrase)
	if err != nil {
		return nil, err
	}
	return keySet.Candidates, nil
}

func remoteSnapshotManifestSet(
	store storage.ObjectStore,
	metadata recovery.Metadata,
	resolvePassphrase PassphraseResolver,
	requestedSnapshotIDs []string,
) (map[string]*backup.Manifest, []byte, error) {
	latestSnapshotID := strings.TrimSpace(metadata.LatestSnapshotID)
	if latestSnapshotID == "" {
		return nil, nil, fmt.Errorf("recovery metadata latest snapshot id is required")
	}

	salt, err := metadata.KDFSalt()
	if err != nil {
		return nil, nil, err
	}
	keys, err := remoteManifestKeys(resolvePassphrase, metadata)
	if err != nil {
		return nil, nil, err
	}

	snapshotIDs := normalizeRequestedSnapshotIDs(latestSnapshotID, requestedSnapshotIDs)
	manifests := make(map[string]*backup.Manifest, len(snapshotIDs))
	for _, id := range snapshotIDs {
		manifest, err := backup.ReadEncryptedSnapshotManifest(store, id, keys)
		if err != nil {
			return nil, nil, err
		}
		manifests[id] = manifest
	}
	return manifests, salt, nil
}

func remoteSnapshotManifestHistory(
	store storage.ObjectStore,
	metadata recovery.Metadata,
	resolvePassphrase PassphraseResolver,
) (map[string]*backup.Manifest, []byte, error) {
	snapshotIDs, err := listRemoteSnapshotIDs(store, strings.TrimSpace(metadata.LatestSnapshotID))
	if err != nil {
		return nil, nil, err
	}
	return remoteSnapshotManifestSet(store, metadata, resolvePassphrase, snapshotIDs)
}

func listRemoteSnapshotIDs(store storage.ObjectStore, latestSnapshotID string) ([]string, error) {
	if store == nil {
		return nil, fmt.Errorf("object store is required")
	}

	keys, err := listStoreKeysWithPrefix(store, backup.RemoteSnapshotManifestKeyPrefix())
	if err != nil {
		return nil, fmt.Errorf("list remote snapshot manifests: %w", err)
	}

	ids := make(map[string]struct{})
	for _, key := range keys {
		snapshotID, ok := backup.RemoteSnapshotManifestIDFromObjectKey(key)
		if !ok {
			continue
		}
		ids[snapshotID] = struct{}{}
	}
	if trimmedLatest := strings.TrimSpace(latestSnapshotID); trimmedLatest != "" {
		ids[trimmedLatest] = struct{}{}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("remote snapshot manifests not found")
	}

	out := make([]string, 0, len(ids))
	for snapshotID := range ids {
		out = append(out, snapshotID)
	}
	sort.Strings(out)
	return out, nil
}

func normalizeRequestedSnapshotIDs(latestSnapshotID string, requestedSnapshotIDs []string) []string {
	ids := make(map[string]struct{}, len(requestedSnapshotIDs)+1)
	if latestSnapshotID != "" {
		ids[latestSnapshotID] = struct{}{}
	}
	for _, snapshotID := range requestedSnapshotIDs {
		trimmed := strings.TrimSpace(snapshotID)
		if trimmed == "" {
			continue
		}
		ids[trimmed] = struct{}{}
	}

	out := make([]string, 0, len(ids))
	for snapshotID := range ids {
		out = append(out, snapshotID)
	}
	sort.Strings(out)
	return out
}

func listStoreKeysWithPrefix(store storage.ObjectStore, prefix string) ([]string, error) {
	if lister, ok := store.(storage.PrefixKeyLister); ok {
		return lister.ListKeysWithPrefix(prefix)
	}
	keys, err := store.ListKeys()
	if err != nil {
		return nil, err
	}

	normalizedPrefix := strings.TrimSpace(strings.ReplaceAll(prefix, "\\", "/"))
	if normalizedPrefix == "" {
		return keys, nil
	}

	filtered := make([]string, 0, len(keys))
	for _, key := range keys {
		if strings.HasPrefix(key, normalizedPrefix) {
			filtered = append(filtered, key)
		}
	}
	return filtered, nil
}

func writeRecoveryCache(manifests map[string]*backup.Manifest, latestSnapshotID string, salt []byte) error {
	latestSnapshotID = strings.TrimSpace(latestSnapshotID)
	latest := manifests[latestSnapshotID]
	if latest == nil {
		return fmt.Errorf("latest snapshot manifest %q is required", latestSnapshotID)
	}
	if err := crypto.ValidateKDFSalt(salt); err != nil {
		return fmt.Errorf("invalid KDF salt: %w", err)
	}
	manifestPath, snapshotDir, err := cachePaths()
	if err != nil {
		return err
	}
	saltPath, err := state.KDFSaltPath()
	if err != nil {
		return err
	}
	existing, err := os.ReadFile(saltPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && !bytes.Equal(existing, salt) {
		entries, listErr := os.ReadDir(snapshotDir)
		if listErr != nil && !os.IsNotExist(listErr) {
			return listErr
		}
		if len(entries) > 0 || fileExists(manifestPath) {
			return fmt.Errorf("local history uses a different recovery salt; use a separate Baxter state directory")
		}
	}

	// A latest or selected fetch is only a subset of history. Stage complete
	// files privately, then merge just those snapshots and publish latest last.
	if err := os.MkdirAll(snapshotDir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(manifestPath), ".recovery-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	snapshotStage := filepath.Join(stage, "snapshots")
	for id, m := range manifests {
		if id == "" || filepath.Base(id) != id || id == "." || id == ".." || m == nil {
			return fmt.Errorf("invalid snapshot %q", id)
		}
		if err := backup.SaveManifest(filepath.Join(snapshotStage, id+".json"), m); err != nil {
			return fmt.Errorf("stage snapshot: %w", err)
		}
	}
	saltTemp := filepath.Join(stage, "salt")
	if err := os.WriteFile(saltTemp, salt, 0o600); err != nil {
		return err
	}
	latestTemp := filepath.Join(stage, "latest")
	if err := backup.SaveManifest(latestTemp, latest); err != nil {
		return err
	}
	for id := range manifests {
		name := id + ".json"
		if err := os.Rename(filepath.Join(snapshotStage, name), filepath.Join(snapshotDir, name)); err != nil {
			return fmt.Errorf("publish snapshot %q: %w", id, err)
		}
	}
	if err := os.Rename(saltTemp, saltPath); err != nil {
		return fmt.Errorf("persist KDF salt: %w", err)
	}
	if err := os.Rename(latestTemp, manifestPath); err != nil {
		return fmt.Errorf("publish latest manifest: %w", err)
	}
	return nil
}

func cachePaths() (string, string, error) {
	manifestPath, err := state.ManifestPath()
	if err != nil {
		return "", "", err
	}
	snapshotDir, err := state.ManifestSnapshotsDir()
	if err != nil {
		return "", "", err
	}
	return manifestPath, snapshotDir, nil
}

func latestLocalSnapshotID(snapshotDir string) (string, error) {
	snapshots, err := backup.ListSnapshotManifests(snapshotDir)
	if err != nil {
		return "", err
	}
	if len(snapshots) == 0 {
		return "", backup.ErrSnapshotNotFound
	}
	return snapshots[0].ID, nil
}

func isLatestSelector(selector string) bool {
	trimmed := strings.TrimSpace(selector)
	return trimmed == "" || strings.EqualFold(trimmed, "latest")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
