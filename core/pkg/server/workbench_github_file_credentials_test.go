//go:build darwin || linux

package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
	"github.com/alswl/apilot/core/pkg/services"
)

type rejectedGitHubCredentialStore struct {
	integrations.WorkbenchCredentialStore
	calls atomic.Int32
}

func (s *rejectedGitHubCredentialStore) Get(context.Context, string) (string, error) {
	s.calls.Add(1)
	return "", common.Err("SOURCE_UNAVAILABLE", "Fixture fallback called")
}

func (s *rejectedGitHubCredentialStore) List(context.Context) ([]string, error) {
	s.calls.Add(1)
	return nil, common.Err("SOURCE_UNAVAILABLE", "Fixture fallback called")
}

func (s *rejectedGitHubCredentialStore) Put(context.Context, string, string) error {
	s.calls.Add(1)
	return common.Err("SOURCE_UNAVAILABLE", "Fixture fallback called")
}

func TestWorkbenchGitHubProfileFileCredentials(t *testing.T) {
	t.Run("legacy_file", func(t *testing.T) { testWorkbenchGitHubCredentialUpgrade(t, true) })
	t.Run("synthetic_legacy_keychain", func(t *testing.T) { testWorkbenchGitHubCredentialUpgrade(t, false) })
}

func testWorkbenchGitHubCredentialUpgrade(t *testing.T, fileHint bool) {
	const fixtureToken = "synthetic-profile-file-token"
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /login/device/code":
			fmt.Fprintf(w, `{"device_code":"fixture-code","user_code":"ABCD-1234","verification_uri":%q,"expires_in":60,"interval":1}`, "https://"+r.Host+"/login/device")
			return
		case "POST /login/oauth/access_token":
			fmt.Fprintf(w, `{"access_token":%q,"token_type":"bearer"}`, fixtureToken)
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+fixtureToken {
			t.Error("fixture expected an authenticated read")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/user":
			fmt.Fprint(w, `{"id":17,"login":"fixture-account"}`)
		case "/user/installations":
			fmt.Fprintf(w, `{"installations":[{"id":1,"app_slug":%q}]}`, services.GitHubAppSlug)
		case "/user/installations/1/repositories":
			fmt.Fprint(w, `{"repositories":[{"id":1,"full_name":"fixture/first","has_issues":true},{"id":2,"full_name":"fixture/second","has_issues":true}]}`)
		case "/repos/fixture/first":
			fmt.Fprint(w, `{"id":1,"full_name":"fixture/first","has_issues":true}`)
		case "/repos/fixture/second":
			fmt.Fprint(w, `{"id":2,"full_name":"fixture/second","has_issues":true}`)
		case "/repos/fixture/first/issues", "/repos/fixture/second/issues":
			fmt.Fprint(w, `[{"id":17,"number":1,"title":"Fixture issue","state":"open","updated_at":"2026-01-01T00:00:00Z"}]`)
		default:
			t.Error("unexpected fixture route")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fixture.Close()

	dir := t.TempDir()
	settings := filepath.Join(dir, "github-credentials.json")
	if fileHint {
		if err := os.WriteFile(settings, []byte(`{"backend":"file"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fallback := &rejectedGitHubCredentialStore{}
	t.Cleanup(func() {
		if fallback.calls.Load() != 0 {
			t.Errorf("file mode used the fallback credential backend %d times", fallback.calls.Load())
		}
	})
	legacy := integrations.NewWorkbenchCredentialFiles(dir)
	open := func(legacyFixture, allowOld bool) (*Runtime, *services.Remote) {
		t.Helper()
		deps := services.WorkbenchGitHubDependencies{
			LegacyCredentials: fallback, APIURL: fixture.URL, AuthURL: fixture.URL, Transport: fixture.Client().Transport,
		}
		if legacyFixture {
			deps.Credentials = legacy
		}
		if allowOld && !fileHint {
			deps.LegacyCredentials = legacy
		}
		r, err := openRuntime(dir, deps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r, services.NewRemote(r.SocketPath)
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if ready() {
				return
			}
		}
		t.Fatalf("%s did not complete", label)
	}
	r, remote := open(true, false)
	auth, err := remote.StartGitHubAuthorization()
	if err != nil {
		t.Fatal(err)
	}
	wait("authorization", func() bool {
		status, err := remote.GitHubAuthorizationStatus(auth.ID)
		return err == nil && status.State == "authorized"
	})
	repositories, err := remote.ListGitHubRepositories(auth.ID)
	if err != nil || !slices.Equal(repositories, []string{"fixture/first", "fixture/second"}) {
		t.Fatal("fixture repositories unavailable after authorization")
	}
	first, err := remote.ConfigureWorkbenchGitHubAuthorized(common.WorkbenchConnection{
		Kind: common.WorkbenchGitHubRepository, Name: "First", Repository: "fixture/first",
	}, auth.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	waitSync := func(r *services.Remote, id string) {
		t.Helper()
		wait("background sync", func() bool {
			result, err := r.WorkbenchSyncDetails(id)
			return err == nil && len(result.Attempts) > 0 && result.Attempts[0].State == "success"
		})
	}
	waitSync(remote, first.ID)
	if first.WriteEnabled {
		t.Fatal("first connection is writable")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := os.ReadFile(filepath.Join(dir, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(db, []byte(fixtureToken)) {
		t.Fatal("credential was persisted to SQLite")
	}

	rewindCredentialFixtureSchema(t, dir)
	candidate, remote := open(false, true)
	repositories, err = remote.ListGitHubRepositories("")
	if err != nil || !slices.Equal(repositories, []string{"fixture/first", "fixture/second"}) {
		t.Fatal("stored authorization was not reusable after restart")
	}
	second, err := remote.ConfigureWorkbenchGitHub(common.WorkbenchConnection{
		Kind: common.WorkbenchGitHubRepository, Name: "Second", Repository: "fixture/second",
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	waitSync(remote, second.ID)
	if second.WriteEnabled {
		t.Fatal("second connection is writable")
	}
	if err := candidate.Close(); err != nil {
		t.Fatal(err)
	}
	// Completed profiles ignore the old selector and the legacy adapter.
	if err := os.WriteFile(settings, []byte("invalid legacy config"), 0600); err != nil {
		t.Fatal(err)
	}
	_, remote = open(false, false)
	repositories, err = remote.ListGitHubRepositories("")
	if err != nil || !slices.Equal(repositories, []string{"fixture/first", "fixture/second"}) {
		t.Fatal("committed authorization did not survive with legacy storage unavailable", err)
	}

}
