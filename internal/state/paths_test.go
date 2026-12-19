package state

import (
	"latch/internal/testhome"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppDirUsesAppSupportOverride(t *testing.T) {
	t.Setenv("LATCH_APP_SUPPORT_DIR", "/tmp/latch-app-dir")
	t.Setenv("LATCH_HOME_DIR", "/tmp/ignored-home")

	got, err := AppDir()
	if err != nil {
		t.Fatalf("AppDir() error = %v", err)
	}

	if got != "/tmp/latch-app-dir" {
		t.Fatalf("AppDir() = %q, want %q", got, "/tmp/latch-app-dir")
	}
}

func TestAppDirUsesHomeOverride(t *testing.T) {
	t.Setenv("LATCH_APP_SUPPORT_DIR", "")
	t.Setenv("LATCH_HOME_DIR", "/tmp/latch-home")

	got, err := AppDir()
	if err != nil {
		t.Fatalf("AppDir() error = %v", err)
	}

	want := filepath.Join("/tmp/latch-home", "Library", "Application Support", AppName)
	if got != want {
		t.Fatalf("AppDir() = %q, want %q", got, want)
	}
}

func TestConfigPathUsesExplicitOverride(t *testing.T) {
	t.Setenv("LATCH_CONFIG_PATH", "/tmp/latch-config.toml")
	t.Setenv("LATCH_APP_SUPPORT_DIR", "/tmp/ignored-app-dir")

	got, err := ConfigPath()
	if err != nil {
		t.Fatalf("ConfigPath() error = %v", err)
	}

	if got != "/tmp/latch-config.toml" {
		t.Fatalf("ConfigPath() = %q, want %q", got, "/tmp/latch-config.toml")
	}
}

func TestAppDirRefusesNonTemporaryDefaultUnderTest(t *testing.T) {
	t.Setenv("LATCH_APP_SUPPORT_DIR", "")
	t.Setenv("LATCH_HOME_DIR", "")
	t.Setenv("HOME", "/Users/someone")
	t.Setenv("XDG_CONFIG_HOME", "/Users/someone/.config")

	if got, err := AppDir(); err == nil {
		t.Fatalf("AppDir() = %q, want refusal outside a temporary directory", got)
	}
	if _, err := ManifestPath(); err == nil {
		t.Fatal("ManifestPath() must fail when the app directory is refused")
	}
}

func TestAppDirAllowsTemporaryHomeUnderTest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LATCH_APP_SUPPORT_DIR", "")
	t.Setenv("LATCH_HOME_DIR", "")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	got, err := AppDir()
	if err != nil {
		t.Fatalf("AppDir() error = %v", err)
	}
	if !strings.HasPrefix(got, home) {
		t.Fatalf("AppDir() = %q, want it under %q", got, home)
	}
}

func TestMain(m *testing.M) {
	testhome.Main(m)
}

func TestUpgradeStateDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BAXTER_HOME_DIR", home)
	parent := filepath.Join(home, "Library", "Application Support")
	current, legacy := filepath.Join(parent, "latch"), filepath.Join(parent, "baxter")
	check := func(want string) {
		t.Helper()
		if got, err := AppDir(); err != nil || got != want {
			t.Fatalf("AppDir() = %q, %v, want %q", got, err, want)
		}
	}
	check(current)
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	check(legacy)
	if err := os.Mkdir(current, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := AppDir(); err == nil {
		t.Fatal("ambiguous state directories accepted")
	}
	t.Setenv("BAXTER_APP_SUPPORT_DIR", legacy)
	check(legacy)
	t.Setenv("LATCH_APP_SUPPORT_DIR", current)
	check(current)
}
