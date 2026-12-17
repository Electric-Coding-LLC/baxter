package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"baxter/internal/backup"
	"baxter/internal/config"
	"baxter/internal/recovery"
	"baxter/internal/state"
	"baxter/internal/storage"
)

func safetyFixture(t *testing.T) (*config.Config, storage.ObjectStore) {
	t.Helper()
	setCLIHome(t)
	t.Setenv(passphraseEnv, "fixture-passphrase")
	cfg := config.DefaultConfig()
	cfg.BackupRoots = []string{t.TempDir()}
	return cfg, testRecoveryBootstrapStore(t)
}

func TestBackupRefusesMissingMasterKeyMetadata(t *testing.T) {
	cfg, store := safetyFixture(t)
	path := filepath.Join(cfg.BackupRoots[0], "file")
	if err := os.WriteFile(path, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runBackup(cfg); err != nil {
		t.Fatal(err)
	}
	metadata, err := store.GetObject(recovery.MetadataObjectKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteObject(recovery.MetadataObjectKey()); err != nil {
		t.Fatal(err)
	}
	before, err := store.ListKeys()
	if err != nil {
		t.Fatal(err)
	}
	if err := runBackup(cfg); err == nil || !strings.Contains(err.Error(), "metadata") {
		t.Fatalf("expected missing metadata failure, got %v", err)
	}
	after, err := store.ListKeys()
	if err != nil || !slices.Equal(before, after) {
		t.Fatalf("store changed: %v, %v", after, err)
	}
	if err := store.PutObject(recovery.MetadataObjectKey(), metadata); err != nil {
		t.Fatal(err)
	}
	if err := runVerify(cfg, verifyOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestGCProtectsUncachedHistory(t *testing.T) {
	cfg, store := safetyFixture(t)
	path := filepath.Join(cfg.BackupRoots[0], "file")
	id, key := seedRemoteRecoveryHistory(t, cfg, store, os.Getenv(passphraseEnv), path, [][]byte{[]byte("remote only"), []byte("cached")})
	if _, err := loadRestoreManifest(cfg, "latest"); err != nil {
		t.Fatal(err)
	}
	unrelated := "other-backup/sha256/file.enc"
	if err := store.PutObject(unrelated, []byte("unrelated")); err != nil {
		t.Fatal(err)
	}
	if err := runGC(cfg, gcOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetObject(key); err != nil {
		t.Errorf("GC deleted uncached file: %v", err)
	}
	if _, err := store.GetObject(unrelated); err != nil {
		t.Errorf("GC deleted unrelated key: %v", err)
	}
	if err := runVerify(cfg, verifyOptions{Snapshot: id}); err != nil {
		t.Fatal(err)
	}
}

func TestGCFailureDoesNotPruneOrDelete(t *testing.T) {
	cfg, store := safetyFixture(t)
	path := filepath.Join(cfg.BackupRoots[0], "file")
	id, _ := seedRemoteRecoveryHistory(t, cfg, store, os.Getenv(passphraseEnv), path, [][]byte{[]byte("one"), []byte("two")})
	if err := runRecoveryBootstrap(cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Retention.ManifestSnapshots = 1
	key, err := backup.RemoteSnapshotManifestObjectKey(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutObject(key, []byte("damaged")); err != nil {
		t.Fatal(err)
	}
	orphan := backup.ObjectKeyForPath("orphan")
	if err := store.PutObject(orphan, []byte("orphan")); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		if err := runGC(cfg, gcOptions{DryRun: dryRun}); err == nil {
			t.Fatalf("expected GC to fail, dryRun=%v", dryRun)
		}
	}
	if _, err := store.GetObject(orphan); err != nil {
		t.Fatal(err)
	}
	dir, err := state.ManifestSnapshotsDir()
	if err != nil {
		t.Fatal(err)
	}
	snapshots, err := backup.ListSnapshotManifests(dir)
	if err != nil || len(snapshots) != 2 {
		t.Fatalf("lost local history: %v, %v", snapshots, err)
	}
}

func TestGCPreviewUsesPostPruneReferences(t *testing.T) {
	cfg, store := safetyFixture(t)
	cfg.Retention.ManifestSnapshots = 1
	dir, err := state.ManifestSnapshotsDir()
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"old", "new"} {
		entry := backup.ManifestEntry{Path: name}
		if err := store.PutObject(backup.ResolveObjectKey(entry), []byte(name)); err != nil {
			t.Fatal(err)
		}
		m := &backup.Manifest{CreatedAt: time.Unix(int64(i), 0), Entries: []backup.ManifestEntry{entry}}
		if _, err := backup.SaveSnapshotManifest(dir, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, dryRun := range []bool{true, false} {
		out, err := captureStdout(t, func() error { return runGC(cfg, gcOptions{DryRun: dryRun}) })
		if err != nil {
			t.Fatal(err)
		}
		want, remaining := "deleted=1", 1
		if dryRun {
			want, remaining = "would_delete=1", 2
		}
		if !strings.Contains(out, want) {
			t.Fatalf("expected %s, got %s", want, out)
		}
		keys, err := store.ListKeys()
		if err != nil || len(keys) != remaining {
			t.Fatalf("keys=%v err=%v", keys, err)
		}
	}
}

func TestBackupRefusesLostSystemObjectsAndWrongLegacyPassword(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "lost system directory", true: "wrong legacy passphrase"}[legacy], func(t *testing.T) {
			cfg, store := safetyFixture(t)
			if err := os.WriteFile(filepath.Join(cfg.BackupRoots[0], "document"), []byte("contents"), 0o600); err != nil {
				t.Fatal(err)
			}
			if legacy {
				manifest, err := state.ManifestPath()
				if err != nil {
					t.Fatal(err)
				}
				snapshots, err := state.ManifestSnapshotsDir()
				if err != nil {
					t.Fatal(err)
				}
				seedLegacyBackupSet(t, cfg, store, manifest, snapshots, "original")
			} else {
				if err := runBackup(cfg); err != nil {
					t.Fatal(err)
				}
				keys, err := store.ListKeys()
				if err != nil {
					t.Fatal(err)
				}
				for _, key := range keys {
					if backup.IsSystemObjectKey(key) {
						if err := store.DeleteObject(key); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if err := runBackup(cfg); err == nil {
				t.Fatal("created a key over unreadable data")
			}
			if _, err := recovery.ReadMetadata(store); err != recovery.ErrMetadataNotFound {
				t.Fatalf("expected no new metadata, got %v", err)
			}
		})
	}
}
