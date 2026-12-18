//go:build darwin || linux

package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/integrations"
	"github.com/alswl/apilot/core/pkg/services"
)

// Remove tables introduced after schema 025 from this disposable fixture.
func rewindCredentialFixtureSchema(t *testing.T, dir string) {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE workbench_usage_model_requests; DROP TABLE workbench_usage_coverage;
		DROP TABLE workbench_credential_imports; PRAGMA user_version=25`); err != nil {
		t.Fatal(err)
	}
}

func decodeCredentialFixture(t *testing.T, raw []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

func TestWorkbenchBYOKCredentialUpgrade(t *testing.T) {
	if os.Getenv("APILOT_TEST_PI") != "1" {
		t.Skip("set APILOT_TEST_PI=1 for the pinned Pi loopback fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	legacyDir := filepath.Join(dir, "synthetic-legacy-byok")
	if err := os.Mkdir(legacyDir, 0700); err != nil {
		t.Fatal(err)
	}
	legacy := integrations.NewWorkbenchCredentialFiles(legacyDir)
	const key = "synthetic-307-byok"
	open := func(deps services.WorkbenchBYOKDependencies) *services.Service {
		t.Helper()
		s, err := services.NewWithWorkbenchBYOKDependencies(dir, func(path string) (services.Store, error) { return dal.Open(path) },
			services.BuiltinWorkbenchPluginRegistry(), services.ObsidianSyncOptions{}, services.WorkbenchGitHubDependencies{LegacyCredentials: &rejectedGitHubCredentialStore{}}, deps)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	old := open(services.WorkbenchBYOKDependencies{Credentials: legacy})
	saved, err := old.SaveWorkbenchBYOK(ctx, common.WorkbenchBYOKConfigInput{Endpoint: "https://api.deepseek.com", Model: "deepseek-flash", Credential: key})
	if err != nil || saved.State != "configured" {
		t.Fatal("could not seed prior BYOK configuration", err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	rewindCredentialFixtureSchema(t, dir)

	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+key {
			t.Error("provider did not receive the synthetic credential")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Ready.\"},\"finish_reason\":null}]}\n\n"+
			"data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"deepseek-flash\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "api.deepseek.com" || req.URL.Path != "/chat/completions" {
			return nil, fmt.Errorf("unexpected fixture destination")
		}
		local := req.Clone(req.Context())
		local.URL.Host = target.Host
		return upstream.Client().Transport.RoundTrip(local)
	})
	probe := func(source integrations.WorkbenchCredentialStore, clear bool) {
		t.Helper()
		s := open(services.WorkbenchBYOKDependencies{LegacyCredentials: source, Transport: transport, Timeout: 5 * time.Second})
		socket := config.HTTPSocketPath(dir)
		api, err := listenWorkbenchHTTP(s, socket, dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { api.close(); _ = s.Close() }()
		remote := services.NewRemote(config.SocketPath(dir))
		call := func(method string, in any) []byte {
			t.Helper()
			raw, err := remote.CallWorkbench(ctx, method, in)
			if err != nil {
				t.Fatalf("%s: %v", method, err)
			}
			return raw
		}
		var status common.WorkbenchBYOKStatus
		decodeCredentialFixture(t, call("workbench.byok.status", nil), &status)
		if status.ConfigVersion != saved.ConfigVersion || status.Model != saved.Model {
			t.Fatal("migration changed readback identity")
		}
		var run common.WorkbenchBYOKRun
		decodeCredentialFixture(t, call("workbench.byok.start", common.WorkbenchBYOKRunInput{Purpose: "connection_check", AllowEgress: true}), &run)
		for run.Status == "running" && ctx.Err() == nil {
			time.Sleep(25 * time.Millisecond)
			decodeCredentialFixture(t, call("workbench.byok.run", map[string]string{"id": run.ID}), &run)
		}
		if run.Status != "succeeded" || run.Code != "connection_verified" {
			t.Fatalf("probe failed: %s / %s", run.Status, run.Code)
		}
		if clear {
			decodeCredentialFixture(t, call("workbench.byok.save", common.WorkbenchBYOKConfigInput{
				Endpoint: saved.Endpoint, Model: saved.Model,
			}), &status)
			decodeCredentialFixture(t, call("workbench.byok.clear", nil), &status)
			if status.State != "unconfigured" {
				t.Fatal("clear did not retire the migrated configuration")
			}
		}
	}
	probe(legacy, false)
	trap := &rejectedGitHubCredentialStore{}
	probe(trap, true)
	reopened := open(services.WorkbenchBYOKDependencies{LegacyCredentials: trap})
	status, err := reopened.WorkbenchBYOKStatus()
	if err != nil || status.State != "unconfigured" {
		t.Fatal("cleared credential reappeared after restart", err)
	}
	refs, err := legacy.List(ctx)
	if err != nil || len(refs) != 1 {
		t.Fatal("candidate removed the legacy rollback copy", err)
	}
	if trap.calls.Load() != 0 {
		t.Fatal("restart accessed the legacy adapter")
	}
}
