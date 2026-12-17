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

const appUsage = "usage: baxter app run | scheduled | status | list | verify [--snapshot ID] | drill [--snapshot ID] | recover --to NEW_DIR [--snapshot ID] | prune [--apply]"

func runApplication(cfg *config.Config, args []string) error {
	if cfg.Application == nil {
		return errors.New("explicit [application] configuration required")
	}
	if len(args) == 0 {
		return errors.New(appUsage)
	}
	action := args[0]
	flags := flag.NewFlagSet("app "+action, flag.ContinueOnError)
	var id, to string
	var apply bool
	switch action {
	case "run", "scheduled", "list", "status":
	case "verify", "drill", "recover":
		flags.StringVar(&id, "snapshot", "latest", "stored snapshot ID")
		if action == "recover" {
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
	pass, err := encryptionPassphrase(cfg)
	if err != nil {
		return err
	}
	writing := action == "run" || action == "scheduled"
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
