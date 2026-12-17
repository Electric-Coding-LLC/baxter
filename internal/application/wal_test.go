package application

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestStageIncludesCommittedWALWrites(t *testing.T) {
	dir := seed(t)
	must(t, os.Remove(filepath.Join(dir, InventoryName)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-batch", "-bail", "-init", "/dev/null", filepath.Join(dir, dbName))
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	defer func() { in.Close(); must(t, cmd.Wait()) }()
	_, err = fmt.Fprintln(in, "PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; UPDATE store_metadata SET operational_writes=13;\n.print ready")
	must(t, err)
	read := bufio.NewScanner(out)
	for read.Scan() && read.Text() != "ready" {
	}
	if read.Text() != "ready" {
		t.Fatal("WAL writer unavailable")
	}
	const query = "SELECT operational_writes FROM store_metadata"
	raw, err := sqlite(ctx, dir, "file:"+dbName+"?immutable=1", query)
	must(t, err)
	if raw != "12" {
		t.Fatalf("expected uncheckpointed change, main file has %s", raw)
	}
	staged := filepath.Join(t.TempDir(), "data")
	must(t, stage(ctx, dir, staged))
	got, err := sqlite(ctx, staged, "file:"+dbName+"?immutable=1", query)
	must(t, err)
	if got != "13" {
		t.Fatalf("staged database lost committed WAL transaction: %s", got)
	}
}
