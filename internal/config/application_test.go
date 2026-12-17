package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplicationCommandMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.toml")
	for _, setting := range []string{`exporter="/legacy"`, `snapshot_command=["/some path/program","--mode"]`} {
		if err := os.WriteFile(path, []byte("[application]\nlocal_repository=\"/repo\"\n"+setting), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if strings.HasPrefix(setting, "exporter") {
			if err == nil || !strings.Contains(err.Error(), "snapshot_command") {
				t.Fatal("missing migration guidance")
			}
			continue
		}
		if err != nil || len(cfg.Application.SnapshotCommand) != 2 || cfg.Application.SnapshotCommand[0] != "/some path/program" {
			t.Fatalf("command parsing: %v", err)
		}
	}
}
