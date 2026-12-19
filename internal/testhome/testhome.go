// Package testhome gives a test process a private home directory so tests
// can never read or write the real Latch state of the machine running them.
package testhome

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Main runs m with HOME and XDG_CONFIG_HOME pointing at a fresh temporary
// directory and with production runtime overrides removed. Individual tests
// may narrow it further with t.Setenv.
func Main(m *testing.M) {
	keepGoCaches()
	homeDir, err := os.MkdirTemp("", "latch-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{
		"LATCH_APP_SUPPORT_DIR", "LATCH_HOME_DIR", "LATCH_CONFIG_PATH", "LATCH_PASSPHRASE",
		"BAXTER_APP_SUPPORT_DIR", "BAXTER_HOME_DIR", "BAXTER_CONFIG_PATH", "BAXTER_PASSPHRASE",
	} {
		if err := os.Unsetenv(name); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME"} {
		if err := os.Setenv(name, homeDir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(homeDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

// keepGoCaches pins the Go build and module caches to their current
// locations, so tests that invoke the go tool do not rebuild them inside the
// temporary home.
func keepGoCaches() {
	if os.Getenv("GOPATH") == "" {
		if home, err := os.UserHomeDir(); err == nil {
			os.Setenv("GOPATH", filepath.Join(home, "go"))
		}
	}
	if os.Getenv("GOCACHE") == "" {
		if cacheDir, err := os.UserCacheDir(); err == nil {
			os.Setenv("GOCACHE", filepath.Join(cacheDir, "go-build"))
		}
	}
}
