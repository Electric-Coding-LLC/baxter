package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"baxter/internal/application"
	"baxter/internal/config"
	"baxter/internal/crypto"
)

type health struct {
	Snapshot  string    `json:"snapshot"`
	Completed time.Time `json:"completed"`
	Verified  time.Time `json:"verified"`
	Drilled   time.Time `json:"drilled"`
}

func loadHealth(dir string) (health, error) {
	var record health
	data, err := os.ReadFile(filepath.Join(dir, "health.json"))
	if os.IsNotExist(err) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	return record, err
}

func showHealth(dir string, now time.Time) error {
	record, err := loadHealth(dir)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(record); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "pending")); !os.IsNotExist(err) {
		return errors.New("scheduled run still active or failed")
	}
	if record.Snapshot == "" || record.Verified.After(now) || record.Drilled.After(now) || record.Completed.After(now) || now.Sub(record.Completed) > 2*time.Hour || now.Sub(record.Verified) > 26*time.Hour || now.Sub(record.Drilled) > 8*24*time.Hour {
		return errors.New("application recovery overdue or never run")
	}
	return nil
}

func maintain(ctx context.Context, repo *application.Repository, a *config.ApplicationConfig, dir, work string, now time.Time) error {
	record, err := loadHealth(dir)
	if err != nil {
		return err
	}
	drillDue := now.Sub(record.Drilled) >= 7*24*time.Hour || record.Drilled.After(now)
	if drillDue || now.Sub(record.Verified) >= 24*time.Hour || record.Verified.After(now) {
		if drillDue {
			if err := repo.Restore(ctx, repo.Latest, filepath.Join(work, "drill")); err != nil {
				return err
			}
			record.Drilled = now
		} else if err := repo.Verify(repo.Latest); err != nil {
			return err
		}
		record.Verified = now
		if a.RemoteSnapshots > 0 {
			if _, err := repo.Prune(a.RemoteSnapshots, true); err != nil {
				return err
			}
		}
	}
	if a.HeartbeatAccount != "" {
		endpoint, err := crypto.PassphraseFromKeychain("baxter-heartbeat", a.HeartbeatAccount)
		if err != nil {
			return err
		}
		if err := sendHeartbeat(ctx, endpoint); err != nil {
			return err
		}
	}
	record.Snapshot = repo.Latest
	record.Completed = now
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	tmp := filepath.Join(work, "health.json")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "health.json")); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, "pending"))
}

// An external missing-heartbeat monitor can report a powered-off host.
// Never print the private URL or forward it to a redirect.
func sendHeartbeat(ctx context.Context, endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("invalid HTTPS heartbeat endpoint")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("invalid heartbeat endpoint")
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(request)
	if err != nil {
		return errors.New("heartbeat delivery failed")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("heartbeat returned HTTP %d", res.StatusCode)
	}
	return nil
}
