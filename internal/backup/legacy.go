package backup

import (
	"fmt"
	"os"

	"baxter/internal/crypto"
	"baxter/internal/recovery"
	"baxter/internal/storage"
)

// BackupKeys resolves the existing master key before looking at local state.
// A local KDF salt alone can never reconstruct a random master key.
func BackupKeys(opts recovery.ResolveKeySetOptions, manifestPath, snapshotDir, saltPath string) (recovery.KeySet, error) {
	opts.ValidateKeyCreation = func(metadata *recovery.Metadata) error {
		if metadata != nil {
			// Old metadata without a wrapped key must still unlock the last snapshot.
			keys, err := recovery.KeySetFromMetadata(*metadata, opts.Passphrase)
			if err != nil {
				return err
			}
			if _, err := ReadEncryptedSnapshotManifest(opts.Store, metadata.LatestSnapshotID, keys.Candidates); err != nil {
				return fmt.Errorf("cannot verify legacy recovery metadata: %w", err)
			}
			return nil
		}
		return validateMissingMetadata(manifestPath, snapshotDir, saltPath, opts.Store, opts.Passphrase)
	}
	return recovery.ResolveKeySet(opts)
}

func validateMissingMetadata(manifestPath, snapshotDir, saltPath string, store storage.ObjectStore, passphrase string) error {
	keys, err := store.ListKeys()
	if err != nil {
		return fmt.Errorf("check existing backup objects: %w", err)
	}
	_, statErr := os.Stat(manifestPath)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	snapshots, err := ListSnapshotManifests(snapshotDir)
	if err != nil {
		return err
	}
	if len(keys) == 0 && os.IsNotExist(statErr) && len(snapshots) == 0 {
		return nil
	}

	// Old stores had no system objects. Verify their ciphertext before
	// migration, including when all remote system files have been lost.
	missing := fmt.Errorf("%w for existing backup set; recover the original system/recovery.json before backing up", recovery.ErrMetadataNotFound)
	if statErr != nil || len(keys) == 0 {
		return missing
	}
	for _, key := range keys {
		if !isBackupDataKey(key) {
			return missing
		}
	}
	salt, err := os.ReadFile(saltPath)
	if err != nil {
		return fmt.Errorf("%w: read legacy salt: %w", missing, err)
	}
	legacy, err := recovery.LegacyKeySet(passphrase, salt)
	if err != nil {
		return fmt.Errorf("%w: %w", missing, err)
	}
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		return err
	}
	outstanding := make(map[string]struct{})
	addManifestObjectKeys(outstanding, manifest)
	if len(outstanding) == 0 {
		return missing
	}
	for _, key := range keys {
		payload, err := store.GetObject(key)
		if err != nil {
			return fmt.Errorf("read legacy object %s: %w", key, err)
		}
		if _, err := crypto.DecryptBytesWithAnyKey(legacy.Candidates, payload); err != nil {
			return fmt.Errorf("%w: failed to authenticate legacy object %s: %w", missing, key, err)
		}
		delete(outstanding, key)
	}
	if len(outstanding) != 0 {
		return fmt.Errorf("%w: legacy manifest references missing objects", missing)
	}
	return nil
}
