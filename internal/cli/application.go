package cli

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"baxter/internal/application"
	"baxter/internal/config"
	"baxter/internal/recovery"
	"baxter/internal/state"
	"baxter/internal/storage"
)

const appUsage = "usage: baxter app preflight | run | scheduled | status | list | verify [--snapshot ID] | drill [--snapshot ID] | key-copy --to NEW_FILE | recover --to NEW_DIR [--snapshot ID] [--key-copy FILE] [--workspace] | prune [--apply]"

func runApplication(cfg *config.Config, args []string) error {
	if cfg.Application == nil {
		return errors.New("explicit [application] configuration required")
	}
	if len(args) == 0 {
		return errors.New(appUsage)
	}
	action := args[0]
	flags := flag.NewFlagSet("app "+action, flag.ContinueOnError)
	var id, to, keyCopy string
	var apply, workspace bool
	switch action {
	case "preflight", "run", "scheduled", "status":
	case "key-copy":
		flags.StringVar(&to, "to", "", "new file for wrapped recovery metadata")
	case "list":
		flags.StringVar(&keyCopy, "key-copy", "", "use a saved recovery file")
	case "verify", "drill", "recover":
		flags.StringVar(&keyCopy, "key-copy", "", "use a saved recovery file")
		flags.StringVar(&id, "snapshot", "latest", "stored snapshot ID")
		if action == "recover" {
			flags.BoolVar(&workspace, "workspace", false, "stage an inactive workspace in the new directory")
			flags.StringVar(&to, "to", "", "new absolute destination")
		}
	case "prune":
		flags.BoolVar(&apply, "apply", false, "apply remote expiration")
	default:
		return errors.New(appUsage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(appUsage)
	}
	a := cfg.Application
	setID := recovery.BackupSetID(cfg)
	if a.LocalRepository != "" {
		setID = "file:" + filepath.Clean(a.LocalRepository)
	}
	base, err := state.AppDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "applications", fmt.Sprintf("%x", sha256.Sum256([]byte(setID))))
	if action == "status" {
		return showHealth(dir, time.Now())
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "job.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("application job locked: %w", err)
	}
	work, err := os.MkdirTemp(dir, "job-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if action == "scheduled" {
		if err := os.WriteFile(filepath.Join(dir, "pending"), []byte(time.Now().UTC().Format(time.RFC3339)), 0600); err != nil {
			return err
		}
	}
	var store storage.ObjectStore
	if a.LocalRepository != "" {
		store = storage.NewLocalClient(a.LocalRepository)
	} else {
		store, err = objectStoreFromConfig(cfg)
		if err != nil {
			return err
		}
	}
	if keyCopy != "" {
		store, err = application.WithKeyCopy(store, keyCopy)
		if err != nil {
			return err
		}
	}
	pass, err := encryptionPassphrase(cfg)
	if err != nil {
		return err
	}
	writing := action == "run" || action == "scheduled" || action == "preflight"
	repo, err := application.Open(store, setID, pass, writing)
	if err != nil {
		return err
	}
	if id == "latest" {
		id = repo.Latest
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	switch action {
	case "key-copy":
		return repo.SaveKeyCopy(to)
	case "preflight":
		src, err := os.Stat(a.Source)
		if err != nil || !src.IsDir() || !filepath.IsAbs(a.Source) {
			return errors.New("absolute source directory required")
		}
		app, err := os.Stat(a.Exporter)
		if err != nil || !app.Mode().IsRegular() || app.Mode().Perm()&0111 == 0 || !filepath.IsAbs(a.Exporter) {
			return errors.New("absolute application executable required")
		}
		if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
			return err
		}
		if _, err := repo.List(); err != nil {
			return err
		}
		if repo.Latest != "" {
			return repo.Verify(repo.Latest)
		}
		return nil
	case "list":
		ids, err := repo.List()
		if err != nil {
			return err
		}
		for _, snapshot := range ids {
			fmt.Printf("%s latest=%t\n", snapshot, snapshot == repo.Latest)
		}
		return nil
	case "prune":
		plan, err := repo.Prune(a.RemoteSnapshots, apply)
		if err != nil {
			return err
		}
		fmt.Printf("apply=%t expired_snapshots=%d unreferenced_objects=%d\n", apply, len(plan.Snapshots), len(plan.Objects))
		for _, snapshot := range plan.Snapshots {
			fmt.Println(snapshot)
		}
		return nil
	case "verify":
		if err := repo.Verify(id); err != nil {
			return err
		}
		fmt.Printf("verified snapshot=%s\n", id)
		return nil
	case "drill", "recover":
		if action == "drill" {
			to = filepath.Join(work, "drill")
		}
		if err := repo.Restore(ctx, id, to); err != nil {
			return err
		}
		if workspace {
			if err := os.Rename(filepath.Join(to, "export", application.InventoryName), filepath.Join(to, application.InventoryName)); err != nil {
				return err
			}
			if err := os.Rename(filepath.Join(to, "export"), filepath.Join(to, "workspace")); err != nil {
				return err
			}
		}
		fmt.Printf("%s complete snapshot=%s\n", action, id)
		return nil
	}
	export, err := application.Capture(ctx, a.Source, a.Exporter, work)
	if err != nil {
		return err
	}
	result, err := repo.Backup(ctx, export, work)
	if err != nil {
		return err
	}
	fmt.Printf("published snapshot=%s files=%d uploaded=%d\n", repo.Latest, result.Total, result.Uploaded)
	if action == "scheduled" {
		return maintain(ctx, repo, a, dir, work, time.Now().UTC())
	}
	return nil
}
