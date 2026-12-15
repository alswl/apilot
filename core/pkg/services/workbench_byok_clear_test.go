package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/dal"
)

type clearTestCredentials struct {
	entries  map[string]string
	deletes  []string
	failures int
	reads    int
}

func (c *clearTestCredentials) Put(_ context.Context, ref, secret string) error {
	c.entries[ref] = secret
	return nil
}
func (c *clearTestCredentials) Get(_ context.Context, ref string) (string, error) {
	c.reads++
	return c.entries[ref], nil
}
func (c *clearTestCredentials) Delete(_ context.Context, ref string) error {
	c.deletes = append(c.deletes, ref)
	if c.failures > 0 {
		c.failures--
		return errors.New("synthetic transient deletion error")
	}
	delete(c.entries, ref)
	return nil
}
func (c *clearTestCredentials) List(context.Context) ([]string, error) {
	return nil, errors.New("unexpected credential enumeration")
}

type clearTestTransport struct{ calls int }

func (c *clearTestTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, errors.New("unexpected inference transport")
}

func TestWorkbenchBYOKClearRetriesCredentialDeletion(t *testing.T) {
	for _, retryWithSave := range []bool{false, true} {
		name := "clear after restart"
		if retryWithSave {
			name = "save replacement"
		}
		t.Run(name, func(t *testing.T) {
			profile := t.TempDir()
			credentials := &clearTestCredentials{entries: make(map[string]string), failures: 1}
			transport := &clearTestTransport{}
			var db *dal.Store
			open := func() *Service {
				t.Helper()
				service, err := NewWithWorkbenchBYOKDependencies(profile, func(path string) (Store, error) {
					store, err := dal.Open(path)
					db = store
					return store, err
				}, BuiltinWorkbenchPluginRegistry(), ObsidianSyncOptions{}, WorkbenchGitHubDependencies{},
					WorkbenchBYOKDependencies{Credentials: credentials, Transport: transport})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { service.Close() })
				return service
			}
			service := open()
			input := common.WorkbenchBYOKConfigInput{Endpoint: "https://clear.example/v1", Model: "synthetic-model", Credential: "synthetic-original"}
			approved, err := service.SaveWorkbenchBYOK(t.Context(), input)
			if err != nil || approved.ConfigVersion == "" {
				t.Fatalf("fixture configuration: %v", err)
			}
			original, err := db.WorkbenchBYOKConfig()
			if err != nil || original.CredentialRef == "" {
				t.Fatalf("fixture reference missing: %v", err)
			}
			if _, err := service.ClearWorkbenchBYOK(t.Context()); err == nil || common.ProtocolError(err).Code != "SOURCE_UNAVAILABLE" {
				t.Fatalf("first clear should report the synthetic deletion failure: %v", err)
			}
			if len(credentials.deletes) != 1 || credentials.deletes[0] != original.CredentialRef || len(credentials.entries) != 1 {
				t.Fatalf("first clear fixture: delete attempts=%d entries=%d", len(credentials.deletes), len(credentials.entries))
			}
			t.Log("first Clear returned SOURCE_UNAVAILABLE with one deletion attempt and one stored credential")
			if err := service.Close(); err != nil {
				t.Fatal(err)
			}
			service = open()
			status, err := service.WorkbenchBYOKStatus()
			if err != nil || status.State != "unconfigured" || status.ConfigVersion != "" || status.Endpoint != "" || status.Model != "" {
				t.Fatalf("revoked configuration remains active: state=%s version_present=%t error=%v", status.State, status.ConfigVersion != "", err)
			}
			encoded, err := json.Marshal(status)
			if err != nil || strings.Contains(string(encoded), original.CredentialRef) {
				t.Fatal("status disclosed an internal reference")
			}
			runInput := common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", AllowEgress: true, ConfigVersion: approved.ConfigVersion}
			if _, err := service.StartWorkbenchBYOK(runInput); err == nil || common.ProtocolError(err).Code != "STALE_REVISION" {
				t.Fatalf("old assistant approval should be stale: %v", err)
			}
			if _, err := service.StartWorkbenchBYOK(common.WorkbenchBYOKRunInput{Purpose: "connection_check", AllowEgress: true}); err == nil || common.ProtocolError(err).Code != "CONFLICT" {
				t.Fatalf("revoked configuration should be unavailable to connection check: %v", err)
			}
			if retryWithSave {
				input.Credential = ""
				if _, err := service.SaveWorkbenchBYOK(t.Context(), input); err == nil || common.ProtocolError(err).Code != "INVALID_ARGUMENT" {
					t.Fatalf("saving without a credential should not restore the revoked configuration: %v", err)
				}
				input.Credential = "synthetic-replacement"
				replacement, err := service.SaveWorkbenchBYOK(t.Context(), input)
				if err != nil || replacement.ConfigVersion == "" || replacement.ConfigVersion == approved.ConfigVersion {
					t.Fatalf("replacement configuration: %v", err)
				}
			} else {
				if _, err := service.ClearWorkbenchBYOK(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			_, originalRemains := credentials.entries[original.CredentialRef]
			t.Logf("after retry: delete attempts=%d original credential present=%t credential reads=%d transport calls=%d", len(credentials.deletes), originalRemains, credentials.reads, transport.calls)
			if len(credentials.deletes) != 2 || credentials.deletes[1] != original.CredentialRef || originalRemains {
				t.Fatal("retry did not delete the original credential by the same reference")
			}
			if credentials.reads != 0 || transport.calls != 0 {
				t.Fatal("revoked configuration reached credentials or transport")
			}
			current, err := db.WorkbenchBYOKConfig()
			if err != nil {
				t.Fatal(err)
			}
			if retryWithSave {
				if len(credentials.entries) != 1 || current.CredentialRef == original.CredentialRef || credentials.entries[current.CredentialRef] != input.Credential {
					t.Fatal("expected only the replacement credential")
				}
			} else if len(credentials.entries) != 0 || current != (common.WorkbenchBYOKConfigRecord{}) {
				t.Fatal("successful clear left a credential or configuration")
			}
		})
	}
}
