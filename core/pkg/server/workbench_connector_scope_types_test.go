package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/alswl/apilot/connectors/protocol"
	"github.com/alswl/apilot/core/pkg/common"
)

func TestConnectorScopeEnumArray(t *testing.T) {
	api, auth, _, _ := openScopeEditFixture(t, "scope-types")
	const connections = "/connector-connections"
	input := common.WorkbenchConnectorSaveInput{
		AuthorizationID: auth.ID, EndpointSchemaVersion: 1, ScopeSchemaVersion: 1,
		Scopes: []common.WorkbenchConnectorSelection{{ScopeType: protocol.ScopeProject}},
	}
	invalid := []struct {
		name   string
		config map[string]any
	}{
		{"missing_types", map[string]any{"target": "alpha"}},
		{"empty_array", map[string]any{"target": "alpha", "types": []string{}}},
		{"invalid_enum", map[string]any{"target": "alpha", "types": []string{"request", "unknown"}}},
	}
	expectBadConfig := func(t *testing.T, path string, body any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPut, workbenchPath+path, bytes.NewReader(raw))
		req.Header.Set(common.WorkbenchAPIVersionHeader, common.WorkbenchAPIVersion)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		api.handler.ServeHTTP(response, req)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Connector configuration is invalid") {
			t.Fatalf("PUT %s: want invalid config with HTTP 400, got %d %s", path, response.Code, response.Body.String())
		}
		t.Logf("HTTP %d: %s", response.Code, response.Body.String())
	}
	for _, tc := range invalid {
		t.Run("create_"+tc.name, func(t *testing.T) {
			input.Scopes[0].Config = tc.config
			var result common.WorkbenchConnectorSaveResult
			requestAPI := uc01TestAPI{t: t, handler: api.handler}
			requestAPI.call(http.MethodPut, connections, input, &result)
			if result.ConnectionID != "" || len(result.Scopes) != 1 || result.Scopes[0].ScopeID != "" ||
				result.Scopes[0].Status != "rejected" || result.Scopes[0].ErrorKind != string(protocol.InvalidConfig) {
				t.Fatalf("create did not reject invalid config: %+v", result)
			}
			t.Logf("HTTP 200: status=%s error_kind=%s", result.Scopes[0].Status, result.Scopes[0].ErrorKind)
		})
	}
	var overview workbenchItems[common.WorkbenchConnectorOverview]
	api.call(http.MethodGet, connections, nil, &overview)
	if len(overview.Items) != 0 {
		t.Fatalf("rejected create persisted connections: %+v", overview.Items)
	}

	input.Scopes[0].Config = map[string]any{"target": "alpha", "types": []string{"request", "bug"}}
	var saved common.WorkbenchConnectorSaveResult
	api.call(http.MethodPut, connections, input, &saved)
	if len(saved.Scopes) != 1 || saved.Scopes[0].ScopeID == "" {
		t.Fatalf("create result: %+v", saved)
	}
	path := "/connector-scopes/" + saved.Scopes[0].ScopeID + "/configuration"
	read := func(t *testing.T, want ...string) common.WorkbenchConnectorScopeEdit {
		t.Helper()
		var current common.WorkbenchConnectorScopeEdit
		requestAPI := uc01TestAPI{t: t, handler: api.handler}
		requestAPI.call(http.MethodGet, path, nil, &current)
		raw, err := json.Marshal(current.Boundary.Config["types"])
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		if err := json.Unmarshal(raw, &got); err != nil || !slices.Equal(got, want) {
			t.Fatalf("stored types = %s, want %v (%v)", raw, want, err)
		}
		t.Logf("GET types = %s, revision = %d", raw, current.Revision)
		return current
	}
	before := read(t, "request", "bug")
	var schema struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Type     string `json:"type"`
			MinItems int    `json:"minItems"`
			Items    struct {
				Type string   `json:"type"`
				Enum []string `json:"enum"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(before.ConfigSchema.Schema, &schema); err != nil {
		t.Fatal(err)
	}
	field := schema.Properties["types"]
	if !slices.Contains(schema.Required, "types") || field.Type != "array" || field.MinItems != 1 ||
		field.Items.Type != "string" || !slices.Equal(field.Items.Enum, []string{"request", "task", "bug"}) {
		t.Fatalf("unexpected scope schema: %s", before.ConfigSchema.Schema)
	}
	draft := common.WorkbenchConnectorScopeDraft{
		Revision: before.Revision, ScopeType: protocol.ScopeProject, SchemaVersion: before.ConfigSchema.Version,
		Config: map[string]any{"target": "alpha", "types": []string{"task", "bug"}},
	}
	var preview common.WorkbenchConnectorScopePreview
	api.call(http.MethodPost, path+"/preview", draft, &preview)
	update := common.WorkbenchConnectorScopeUpdate{WorkbenchConnectorScopeDraft: draft, PreviewToken: preview.PreviewToken}
	for _, tc := range invalid {
		t.Run("edit_"+tc.name, func(t *testing.T) {
			rejected := update
			rejected.Config = tc.config
			expectBadConfig(t, path, rejected)
			if current := read(t, "request", "bug"); current.Revision != before.Revision {
				t.Fatalf("rejected edit changed revision to %d", current.Revision)
			}
		})
	}
	api.call(http.MethodPut, path, update, nil)
	if current := read(t, "task", "bug"); current.Revision != before.Revision+1 {
		t.Fatalf("saved edit revision = %d, want %d", current.Revision, before.Revision+1)
	}
}
