package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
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
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("sqlite3 CLI not installed")
	}
	dir := t.TempDir()
	out, err := exec.Command("/usr/bin/sqlite3", "-init", "/dev/null", filepath.Join(dir, dbName),
		"PRAGMA user_version=7; CREATE TABLE store_metadata(singleton,store_id,authority_generation,operational_writes); INSERT INTO store_metadata VALUES(1,'owner','generation',12);").CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	must(t, os.WriteFile(filepath.Join(dir, "authority.json"), []byte(`{"version":1,"storeID":"owner","generation":"generation"}`), 0600))
	seal(t, dir, "one")
	return dir
}

func seal(t *testing.T, dir, version string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, ".localized"), []byte(version), 0600))
	m := inventoryRecord{Version: 1, StoreID: "owner", AuthorityGeneration: "generation", Format: 7, OperationalWrites: 12}
	m.Files.Version = 1
	for _, name := range []string{"authority.json", dbName, ".localized"} {
		path := filepath.Join(dir, name)
		sum, err := digest(path)
		must(t, err)
		info, err := os.Stat(path)
		must(t, err)
		m.Files.Files = append(m.Files.Files, fileRecord{Path: name, Digest: sum, Length: info.Size()})
	}
	data, err := json.Marshal(m)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, InventoryName), data, 0600))
}

func TestRecoveryWithoutMachineStateAndPrune(t *testing.T) {
	ctx := context.Background()
	dir := seed(t)
	store := storage.NewLocalClient(t.TempDir())
	repo, err := Open(store, "test", "key", true)
	must(t, err)
	for i, version := range []string{"one", "one", "two", "three"} {
		seal(t, dir, version)
		result, err := repo.Backup(ctx, dir, t.TempDir())
		must(t, err)
		if result.Uploaded != []int{4, 0, 2, 2}[i] {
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
	if len(plan.Snapshots) != 2 || len(plan.Objects) != 2 || !slices.Equal(before, after) {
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

func TestRejectInvalidExports(t *testing.T) {
	for _, name := range []string{"missing", "extra", "altered", "sidecar", "identity", "link"} {
		t.Run(name, func(t *testing.T) {
			dir := seed(t)
			switch name {
			case "missing":
				must(t, os.Remove(filepath.Join(dir, ".localized")))
			case "extra":
				must(t, os.WriteFile(filepath.Join(dir, "extra"), nil, 0600))
			case "altered":
				must(t, os.WriteFile(filepath.Join(dir, ".localized"), []byte("two"), 0600))
			case "sidecar":
				must(t, os.WriteFile(filepath.Join(dir, dbName+"-wal"), nil, 0600))
			case "identity":
				must(t, os.WriteFile(filepath.Join(dir, "authority.json"), []byte(`{"version":1,"storeID":"other","generation":"generation"}`), 0600))
				seal(t, dir, "one")
			case "link":
				must(t, os.Symlink(dbName, filepath.Join(dir, "link")))
			}
			if _, err := Validate(context.Background(), dir); err == nil {
				t.Fatal("accepted invalid export")
			}
		})
	}
}

func TestCaptureOnlyStagesData(t *testing.T) {
	live := seed(t)
	must(t, os.Remove(filepath.Join(live, InventoryName)))
	must(t, os.WriteFile(filepath.Join(live, "chat-search.sqlite"), []byte("cache"), 0600))
	script := filepath.Join(t.TempDir(), "export")
	t.Setenv("BAXTER_PASSPHRASE", "not-for-exporter")
	must(t, os.WriteFile(script, []byte(`#!/bin/sh
set -eu
test -z "${BAXTER_PASSPHRASE:-}"
test "$1" = "--storage-maintenance"
test "$2" = "backup"
test -f "$4/workspace.sqlite"
test ! -f "$4/chat-search.sqlite"
mkdir "$6"
printf 'staged' > "$4/.localized"
cp "$4/.localized" "$6/value"
`), 0700))
	export, err := Capture(context.Background(), live, script, t.TempDir())
	must(t, err)
	b, err := os.ReadFile(filepath.Join(export, "value"))
	must(t, err)
	if string(b) != "staged" {
		t.Fatal("export missing")
	}
	b, err = os.ReadFile(filepath.Join(live, ".localized"))
	must(t, err)
	if string(b) != "one" {
		t.Fatal("live file changed")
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
	if _, err = r.Backup(context.Background(), seed(t), t.TempDir()); err == nil {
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
	_, err = r.Backup(ctx, seed(t), t.TempDir())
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
