package dal

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/alswl/apilot/core/pkg/common"
)

func TestWorkbenchCredentialUpgradeInventoryAndSchemaFence(t *testing.T) {
	for _, baseline := range []int{24, 25} {
		t.Run(strconv.Itoa(baseline)+"_to_26", func(t *testing.T) {
			checkWorkbenchCredentialUpgrade(t, baseline)
		})
	}
}

func checkWorkbenchCredentialUpgrade(t *testing.T, baseline int) {
	t.Helper()
	ctx := t.Context()
	scope := common.WorkbenchConversationScope{Context: "workbench"}
	var conversationID string
	path := filepath.Join(t.TempDir(), "apilot.db")
	old, err := openAtSchema(path, baseline)
	if err != nil {
		t.Fatal(err)
	}
	ref := common.ID()
	if err := old.SaveWorkbenchBYOKConfig(common.WorkbenchBYOKConfigRecord{CredentialRef: ref, ConfigVersion: common.ID()}); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]string{
		{"bound", "github-issues", "github.com", "42", "authorized"},
		{"unknown", "github-issues", "github.com", "99", "unknown"},
		{"foreign", "third-party", "github.com", "42", "authorized"},
	} {
		if _, err := old.db.Exec("INSERT INTO workbench_connector_connections (id,connector_id,endpoint_ref,account_ref,auth_state) VALUES (?,?,?,?,?)", row[0], row[1], row[2], row[3], row[4]); err != nil {
			t.Fatal(err)
		}
	}
	if baseline == 25 {
		c, err := old.CreateWorkbenchConversation(ctx, scope, 100)
		if err != nil {
			t.Fatal(err)
		}
		conversationID = c.ID
		request, admitted, err := old.AdmitWorkbenchConversationRequest(ctx, scope, c.ID,
			common.WorkbenchConversationSend{RequestID: "first", ClientID: "fixture"}, 100, 120)
		if err != nil || !admitted {
			t.Fatalf("could not seed a schema 025 request: %v", err)
		}
		request.Status = "succeeded"
		claimed, err := old.FinishWorkbenchConversationRequest(ctx, scope, c.ID, request, 101, "retained question", "retained reply", true)
		if err != nil || !claimed {
			t.Fatalf("could not seed a schema 025 exchange: %v", err)
		}
		if err := old.FinishWorkbenchConversationTitle(ctx, c.ID, "Retained topic"); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := openAtSchema(path, 26)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	var version int
	if err := next.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 26 {
		t.Fatalf("expected schema 026, got %d: %v", version, err)
	}
	if baseline == 25 {
		detail, err := next.WorkbenchConversation(ctx, scope, conversationID, 0, 10)
		if err != nil || detail.Conversation.Title != "Retained topic" || len(detail.Turns) != 1 ||
			detail.Turns[0].Question != "retained question" || detail.Turns[0].Reply != "retained reply" {
			t.Fatalf("schema 026 did not retain the existing conversation: %v", err)
		}
		request, err := next.WorkbenchConversationRequest(ctx, scope, conversationID, "first", "fixture", 1)
		if err != nil || request.Status != "succeeded" {
			t.Fatalf("schema 026 did not retain the existing request state: %v", err)
		}
	} else if rows, err := next.ListWorkbenchConversations(ctx, scope, "", 10, 0); err != nil || len(rows) != 0 {
		t.Fatalf("schema 024 did not gain an empty conversation store: %v", err)
	}
	if pending, err := next.WorkbenchCredentialImportPending(t.Context(), "byok", ref); err != nil || !pending {
		t.Fatal("missing eligible BYOK reference", err)
	}
	accounts, err := next.WorkbenchLegacyGitHubIssuesAccounts()
	if err != nil || len(accounts) != 1 || accounts[0] != "42" {
		t.Fatal("unexpected bound GitHub Issues accounts", err)
	}
	if err := next.FinishWorkbenchCredentialImport(t.Context(), "byok", ref); err != nil {
		t.Fatal(err)
	}
	if pending, err := next.WorkbenchCredentialImportPending(t.Context(), "byok", ref); err != nil || pending {
		t.Fatal("committed import was still pending", err)
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if downgraded, err := openAtSchema(path, baseline); err == nil {
		downgraded.Close()
		t.Fatal("the old SQLite schema accepted a migrated profile")
	}
}
