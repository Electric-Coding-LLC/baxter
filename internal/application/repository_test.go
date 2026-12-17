package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"baxter/internal/backup"
	"baxter/internal/recovery"
	"baxter/internal/storage"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.Mkdir(filepath.Join(dir, "assets"), 0700))
	must(t, os.WriteFile(filepath.Join(dir, "assets", "picture"), []byte("unchanged"), 0600))
	seal(t, dir, "one")
	return dir
}

func seal(t *testing.T, dir, version string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, ".localized"), []byte(version), 0600))
}

// A synthetic application with its own snapshot format. It receives only
// literal arguments, and emits its receipt independently of the export tree.
func fixture(t *testing.T, dir string) Command {
	t.Helper()
	script := filepath.Join(t.TempDir(), "test exporter")
	var files []map[string]any
	for _, name := range []string{"assets/picture", ".localized"} {
		path := filepath.Join(dir, name)
		sum, err := digest(path)
		must(t, err)
		info, err := os.Stat(path)
		must(t, err)
		files = append(files, map[string]any{"path": name, "digest": sum, "length": info.Size()})
	}
	data, err := json.Marshal(map[string]any{"version": 1, "applicationID": "owner", "files": files})
	must(t, err)
	must(t, os.WriteFile(script, []byte(`#!/bin/sh
set -eu
test -z "${BAXTER_PASSPHRASE:-}${AWS_SECRET_ACCESS_KEY:-}"
test "$1" = 'prefix ; $HOME'
test "$3" = "--data"
case "$2" in
snapshot|prepare-workspace)
  test "$5" = "--destination"
  mkdir "$6"
  cp -R "$4/assets" "$4/.localized" "$6"
  ;;
validate-snapshot) test -f "$4/assets/picture" ;;
*) exit 2 ;;
esac
echo '`+string(data)+`'
`), 0700))
	return Command{script, "prefix ; $HOME"}
}

func TestRecoveryWithoutMachineStateAndPrune(t *testing.T) {
	ctx := context.Background()
	dir := seed(t)
	store := storage.NewLocalClient(t.TempDir())
	repo, err := Open(store, "test", "key", true)
	must(t, err)
	for i, version := range []string{"one", "one", "two", "three"} {
		seal(t, dir, version)
		repo.Command = fixture(t, dir)
		result, err := repo.Backup(ctx, dir, t.TempDir())
		must(t, err)
		if result.Uploaded != []int{2, 0, 1, 1}[i] {
			t.Fatalf("unexpected upload count %d", result.Uploaded)
		}
	}
	if _, err := Open(store, "test", "wrong", true); err == nil {
		t.Fatal("accepted wrong password")
	}
	if _, err := Open(store, "other", "key", true); err == nil {
		t.Fatal("accepted wrong set")
	}
	fresh, err := Open(store, "test", "key", false)
	must(t, err)
	ids, err := fresh.List()
	must(t, err)
	before, err := store.ListKeys()
	must(t, err)
	plan, err := fresh.Prune(2, false)
	must(t, err)
	after, err := store.ListKeys()
	must(t, err)
	if len(plan.Snapshots) != 2 || len(plan.Objects) != 1 || !slices.Equal(before, after) {
		t.Fatalf("preview %v", plan)
	}
	_, err = fresh.Prune(2, true)
	must(t, err)
	kept, err := fresh.List()
	must(t, err)
	if !slices.Equal(kept, ids[:2]) {
		t.Fatal(kept)
	}
	for i, id := range kept {
		dest := filepath.Join(t.TempDir(), "restored")
		must(t, fresh.Restore(ctx, id, dest))
		got, err := os.ReadFile(filepath.Join(dest, "export", ".localized"))
		must(t, err)
		if string(got) != []string{"three", "two"}[i] {
			t.Fatal("wrong restored point")
		}
		if err := fresh.Restore(ctx, id, dest); err == nil {
			t.Fatal("overwrote existing directory")
		}
	}
}

func TestFailClosed(t *testing.T) {
	ctx := context.Background()
	dir := seed(t)
	store := storage.NewLocalClient(t.TempDir())
	r, err := Open(store, "test", "key", true)
	must(t, err)
	r.Command = fixture(t, dir)
	for range 3 {
		_, err := r.Backup(ctx, dir, t.TempDir())
		must(t, err)
	}
	ids, err := r.List()
	must(t, err)
	key, err := backup.RemoteSnapshotManifestObjectKey(ids[2])
	must(t, err)
	must(t, store.PutObject(key, []byte("bad")))
	if _, err := r.Prune(2, true); err == nil {
		t.Fatal("pruned corrupt history")
	}
	after, err := r.List()
	must(t, err)
	if !slices.Equal(ids, after) {
		t.Fatal("pruned on failure")
	}
	m, err := r.manifest(ids[0])
	must(t, err)
	must(t, store.PutObject(m.Entries[0].ObjectKey, []byte("tampered")))
	if err := r.Verify(ids[0]); err == nil {
		t.Fatal("verified corrupt object")
	}
	dest := filepath.Join(t.TempDir(), "bad")
	if err := r.Restore(ctx, ids[0], dest); err == nil {
		t.Fatal("restored corrupt object")
	}
	if _, err := os.Stat(filepath.Join(dest, "export")); !os.IsNotExist(err) {
		t.Fatal("published partial restore")
	}
	must(t, store.DeleteObject(recovery.MetadataObjectKey()))
	if _, err := Open(store, "test", "key", true); err == nil {
		t.Fatal("replaced lost recovery key")
	}
}

type corruptingStore struct{ *storage.LocalClient }

func (s corruptingStore) PutObject(key string, b []byte) error {
	if strings.HasPrefix(key, "sha256/") {
		b = bytes.Clone(b)
		b[0] ^= 1
	}
	return s.LocalClient.PutObject(key, b)
}

func TestVerifyBeforePublish(t *testing.T) {
	store := corruptingStore{storage.NewLocalClient(t.TempDir())}
	r, err := Open(store, "test", "key", true)
	must(t, err)
	dir := seed(t)
	r.Command = fixture(t, dir)
	if _, err = r.Backup(context.Background(), dir, t.TempDir()); err == nil {
		t.Fatal("accepted a broken upload")
	}
	metadata, err := recovery.ReadMetadata(store)
	must(t, err)
	if metadata.LatestSnapshotID != "" {
		t.Fatal("advanced latest pointer")
	}
	if _, err = r.manifest("../bad"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing selector validation")
	}
}

func TestUseOfflineKeyCopyAfterMetadataLoss(t *testing.T) {
	ctx := context.Background()
	store := storage.NewLocalClient(t.TempDir())
	r, err := Open(store, "test", "key", true)
	must(t, err)
	dir := seed(t)
	r.Command = fixture(t, dir)
	_, err = r.Backup(ctx, dir, t.TempDir())
	must(t, err)
	file := filepath.Join(t.TempDir(), "recovery.json")
	must(t, r.SaveKeyCopy(file))
	if err := r.SaveKeyCopy(file); err == nil {
		t.Fatal("overwrote existing key copy")
	}
	must(t, store.DeleteObject(recovery.MetadataObjectKey()))
	fallback, err := WithKeyCopy(store, file)
	must(t, err)
	recovered, err := Open(fallback, "test", "key", false)
	must(t, err)
	must(t, recovered.Restore(ctx, r.Latest, filepath.Join(t.TempDir(), "restore")))
	if _, err := recovery.ReadMetadata(store); !errors.Is(err, recovery.ErrMetadataNotFound) {
		t.Fatal("unexpected metadata write")
	}
}
