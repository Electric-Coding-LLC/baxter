package backup

import (
	"os"
	"path/filepath"
	"testing"

	"baxter/internal/storage"
)

func TestMissingMetadataTreatsSaltOnlyStateAsFresh(t *testing.T) {
	rootDir := t.TempDir()
	manifestPath := filepath.Join(rootDir, "manifest.json")
	snapshotDir := filepath.Join(rootDir, "manifests")
	saltPath := filepath.Join(rootDir, "kdf_salt.bin")

	if err := os.WriteFile(saltPath, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatalf("write salt: %v", err)
	}

	err := validateMissingMetadata(
		manifestPath,
		snapshotDir,
		saltPath,
		storage.NewLocalClient(filepath.Join(rootDir, "objects")), "test",
	)
	if err != nil {
		t.Fatalf("expected fresh salt-only state: %v", err)
	}
}

func TestMissingMetadataRejectsExistingStoreKeysWithoutMetadata(t *testing.T) {
	rootDir := t.TempDir()
	manifestPath := filepath.Join(rootDir, "manifest.json")
	snapshotDir := filepath.Join(rootDir, "manifests")
	saltPath := filepath.Join(rootDir, "kdf_salt.bin")
	store := storage.NewLocalClient(filepath.Join(rootDir, "objects"))

	if err := os.WriteFile(saltPath, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatalf("write salt: %v", err)
	}
	if err := store.PutObject("system/recovery.json", []byte("metadata")); err != nil {
		t.Fatalf("put object: %v", err)
	}

	err := validateMissingMetadata(manifestPath, snapshotDir, saltPath, store, "test")
	if err == nil {
		t.Fatal("expected existing store keys to require recovery metadata")
	}
}

func TestMissingMetadataRejectsSaltAndRemoteDataAlone(t *testing.T) {
	rootDir := t.TempDir()
	manifestPath := filepath.Join(rootDir, "manifest.json")
	snapshotDir := filepath.Join(rootDir, "manifests")
	saltPath := filepath.Join(rootDir, "kdf_salt.bin")
	store := storage.NewLocalClient(filepath.Join(rootDir, "objects"))

	if err := os.WriteFile(saltPath, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatalf("write salt: %v", err)
	}
	if err := store.PutObject("sha256/file.enc", []byte("blob")); err != nil {
		t.Fatalf("put object: %v", err)
	}

	err := validateMissingMetadata(manifestPath, snapshotDir, saltPath, store, "test")
	if err == nil {
		t.Fatal("salt and remote data cannot prove legacy key ownership")
	}
}
