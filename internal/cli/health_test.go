package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScheduledHealth(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	if showHealth(dir, now) == nil {
		t.Fatal("empty state reported healthy")
	}
	for _, test := range []struct {
		name                   string
		age, verified, drilled time.Duration
		healthy                bool
	}{
		{"new", 0, 0, 0, true}, {"missed backup", 3 * time.Hour, 0, 0, false},
		{"missed verification", 0, 27 * time.Hour, 0, false}, {"missed drill", 0, 0, 9 * 24 * time.Hour, false},
		{"clock changed", 0, -time.Hour, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := health{Snapshot: "id", Completed: now.Add(-test.age), Verified: now.Add(-test.verified), Drilled: now.Add(-test.drilled)}
			b, err := json.Marshal(h)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "health.json"), b, 0600); err != nil {
				t.Fatal(err)
			}
			if (showHealth(dir, now) == nil) != test.healthy {
				t.Fatalf("wrong status for %s", test.name)
			}
		})
	}
}

func TestRejectInsecureHeartbeatWithoutDisclosingURL(t *testing.T) {
	err := sendHeartbeat(context.Background(), "http://example.invalid/private-token")
	if err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("expected redacted heartbeat failure")
	}
}

func TestApplicationRequiresDedicatedConfig(t *testing.T) {
	for _, body := range []string{
		"", "[application]\n", "[application]\nlocal_repository='relative'",
		"[application]\nlocal_repository='/tmp/r'\nremote_snapshots=1",
		"[application]\nlocal_repository='/tmp/r'\nremote_snaphots=7",
		"[application]\nlocal_repository='/tmp/r'\nsource='/tmp'",
		"[application]\n[s3]\nbucket='test'\nregion='test'",
		"backup_roots=['/tmp']\n[application]\nlocal_repository='/var/repo'",
	} {
		path := filepath.Join(t.TempDir(), "config")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Run([]string{"-config", path, "app", "status"}); err == nil || strings.Contains(err.Error(), "overdue") {
			t.Errorf("accepted invalid config %q", body)
		}
	}
}

func TestRecoveryRequiresApplicationForNativeChecks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("[application]\nlocal_repository='/tmp/r'"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"drill"}, {"recover", "--workspace", "--to", t.TempDir()}} {
		err := Run(append([]string{"-config", path, "app"}, args...))
		if err == nil || !strings.Contains(err.Error(), "snapshot_command") {
			t.Fatalf("did not require native validation: %v", err)
		}
	}
}
