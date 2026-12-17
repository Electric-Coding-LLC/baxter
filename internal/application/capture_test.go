package application

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"baxter/internal/storage"
)

func TestRejectInvalidExports(t *testing.T) {
	for _, name := range []string{"missing", "extra", "altered", "link", "duplicate", "parent", "absolute", "empty", "identity", "version", "length", "digest"} {
		t.Run(name, func(t *testing.T) {
			dir := seed(t)
			m, err := fixture(t, dir).run(t.Context(), "validate-snapshot", dir, "")
			must(t, err)
			path := filepath.Join(dir, ".localized")
			switch name {
			case "missing":
				must(t, os.Remove(path))
			case "extra":
				must(t, os.WriteFile(filepath.Join(dir, "extra"), nil, 0600))
			case "altered":
				seal(t, dir, "two")
			case "link":
				must(t, os.Symlink(path, filepath.Join(dir, "link")))
			case "duplicate":
				m.Files[0] = m.Files[1]
			case "parent":
				m.Files[0].Path = "../assets/picture"
			case "absolute":
				m.Files[0].Path = path
			case "empty":
				m.Files = nil
			case "identity":
				m.ApplicationID = " "
			case "version":
				m.Version++
			case "length":
				m.Files[0].Length = nil
			case "digest":
				m.Files[0].Digest = ""
			}
			if m.verify(t.Context(), dir) == nil {
				t.Fatal("accepted invalid inventory")
			}
		})
	}
}

func TestCommandRoundTrip(t *testing.T) {
	t.Setenv("BAXTER_PASSPHRASE", "not-for-exporter")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not-for-exporter")
	dir := seed(t)
	r, err := Open(storage.NewLocalClient(t.TempDir()), "test", "key", true)
	must(t, err)
	r.Command = fixture(t, dir)
	_, err = r.Backup(t.Context(), dir, t.TempDir())
	must(t, err)
	dest := filepath.Join(t.TempDir(), "recovered")
	must(t, r.Restore(t.Context(), r.Latest, dest))
	must(t, r.PrepareWorkspace(t.Context(), r.Latest, dest))
	for _, folder := range []string{"workspace", "export"} {
		b, err := os.ReadFile(filepath.Join(dest, folder, ".localized"))
		must(t, err)
		if string(b) != "one" {
			t.Fatal("bad recovery")
		}
	}
	latest := r.Latest
	script := r.Command[0]
	src, err := os.ReadFile(script)
	must(t, err)
	for _, reply := range []string{strings.ReplaceAll(string(src), "owner", "other"), "#!/bin/sh\necho bad", "#!/bin/sh\necho private >&2\nexit 1"} {
		must(t, os.WriteFile(script, []byte(reply), 0700))
		if _, err := r.Backup(t.Context(), dir, t.TempDir()); err == nil || strings.Contains(err.Error(), "private") || r.Latest != latest {
			t.Fatal("accepted or leaked bad export")
		}
		to := filepath.Join(t.TempDir(), "restore")
		if err := r.Restore(t.Context(), latest, to); err == nil {
			t.Fatal("accepted bad validation")
		}
		if _, err := os.Stat(filepath.Join(to, "export")); !os.IsNotExist(err) {
			t.Fatal("published invalid restore")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Command.run(ctx, "validate-snapshot", dir, ""); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestRefuseNestedStaging(t *testing.T) {
	dir := seed(t)
	alias := filepath.Join(t.TempDir(), "alias")
	must(t, os.Symlink(dir, alias))
	if fixture(t, dir).Preflight(dir, filepath.Join(alias, "assets")) == nil {
		t.Fatal("nested staging")
	}
}
