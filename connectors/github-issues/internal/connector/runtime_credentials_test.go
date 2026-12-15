package connector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alswl/apilot/connectors/protocol"
)

func TestGitHubCredentialUpgradeAndRestart(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	baseline, err := json.Marshal(storedCredential{Access: "synthetic-307-connector"})
	if err != nil {
		t.Fatal(err)
	}
	c := New(dir)
	files := runtimeCredentials{dir: dir, legacy: map[string]bool{"42": true}, readOld: func(namespace, account string) ([]byte, error) {
		if namespace != c.namespace() || account != "42" {
			t.Fatal("read escaped the owning namespace/account")
		}
		return baseline, nil
	}}
	c.loadCredential = files.load
	check := func(c *Connector) {
		t.Helper()
		value, problem := c.token(context.Background(), "42", endpoint)
		if problem != nil || value != "synthetic-307-connector" {
			t.Fatal("saved connector authorization was not reusable", problem)
		}
	}
	check(c)
	reopened := New(dir)
	files.readOld = func(string, string) ([]byte, error) {
		t.Fatal("runtime attempted to read the legacy store")
		return nil, nil
	}
	reopened.loadCredential = files.load
	check(reopened)
	if _, problem := reopened.token(context.Background(), "43", endpoint); problem == nil {
		t.Fatal("unbound account used a saved credential")
	}
	if err := os.Remove(filepath.Join(dir, "runtime-credentials", "42")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "runtime-credentials")); err != nil {
		t.Fatal(err)
	}
	if _, problem := reopened.token(context.Background(), "42", endpoint); problem == nil {
		t.Fatal("a missing runtime value revived an old credential")
	}
}

func TestGitHubCredentialConcurrentUpgradeAndRefresh(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var reads, refreshes atomic.Int32
	legacy, err := json.Marshal(storedCredential{Access: "synthetic-old", Refresh: "synthetic-refresh", Expires: time.Now().Add(-2 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	files := runtimeCredentials{dir: dir, legacy: map[string]bool{"42": true}, readOld: func(string, string) ([]byte, error) {
		reads.Add(1)
		return legacy, nil
	}}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 2 {
		c := New(dir)
		c.loadCredential = files.load
		c.device, _ = NewGitHubDeviceClient("https://github.test", "client", transportFunc(func(req *http.Request) (*http.Response, error) {
			refreshes.Add(1)
			return testAPIResponse(req, 200, `{"access_token":"synthetic-new","refresh_token":"synthetic-next","token_type":"bearer","expires_in":3600,"refresh_token_expires_in":86400}`, nil), nil
		}))
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if got, err := c.token(context.Background(), "42", endpoint); err != nil || got != "synthetic-new" {
				t.Error("concurrent operation did not see the rotated credential", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if reads.Load() != 1 || refreshes.Load() != 1 {
		t.Fatalf("legacy reads=%d refreshes=%d", reads.Load(), refreshes.Load())
	}
}

func TestGitHubCredentialUncertainRefreshIsNotReplayed(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := New(dir)
	var calls int
	device, err := NewGitHubDeviceClient("https://github.test", "client", transportFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, io.ErrUnexpectedEOF
	}))
	if err != nil {
		t.Fatal(err)
	}
	c.device = device
	if err := c.saveCredential("42", GitHubUserCredential{AccessToken: "synthetic-old", RefreshToken: "synthetic-rotation", ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if token, problem := c.token(context.Background(), "42", endpoint); token != "" || problem == nil {
		t.Fatal("expected an uncertain refresh")
	}
	reopened := New(dir)
	reopened.device = device
	if token, problem := reopened.token(context.Background(), "42", endpoint); token != "" || problem == nil || problem.Data.Kind != protocol.AuthRequired {
		t.Fatal("restart did not fence the uncertain refresh")
	}
	if calls != 1 {
		t.Fatalf("uncertain rotation replayed, %d calls", calls)
	}
}
