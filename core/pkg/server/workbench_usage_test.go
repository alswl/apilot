package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

func usageWindow(day time.Time) string {
	return "&from=" + url.QueryEscape(day.Format(time.RFC3339Nano)) + "&to=" + url.QueryEscape(day.AddDate(0, 0, 1).Format(time.RFC3339Nano))
}

func TestWorkbenchUsageCapturesRealConversationRounds(t *testing.T) {
	var calls atomic.Int64
	day := time.Now().UTC().Truncate(24 * time.Hour)
	window := "&from=" + day.Format(time.RFC3339) + "&to=" + day.AddDate(0, 0, 2).Format(time.RFC3339)
	f := &conversationFixture{t: t, dir: t.TempDir()}
	f.transport = byokTestTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		var in struct{ Messages []common.AssistantMessage }
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			return nil, err
		}
		last := in.Messages[len(in.Messages)-1]
		var frames string
		switch {
		case strings.HasPrefix(in.Messages[0].Content, "Write one short plain-text topic title"):
			frames = `{"choices":[{"delta":{"content":"Fixture title"},"finish_reason":"stop"}]}`
		case last.Role == "tool":
			frames = `{"choices":[{"delta":{"content":"Fixture reply"},"finish_reason":"stop"}]}` +
				"\n\ndata: " + `{"choices":[],"usage":{"completion_tokens":7}}`
		case last.Content == "ambiguous":
			return nil, errors.New("synthetic transport lost acknowledgement")
		default:
			frames = `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fixture-sources","type":"function","function":{"name":"task_sources","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":0}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader("data: " + frames + "\n\n"))}, nil
	})
	f.open()
	defer f.close()
	for _, invalid := range []string{
		"view=models",
		"view=models&from=2026-01-01T00:00:00Z&to=2026-04-02T00:00:00Z",
		"view=models&scope_id=fixture" + window,
	} {
		res, err := f.client.Get("http://apilot" + workbenchPath + "/usage?" + invalid)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("invalid query status: %d (%s)", res.StatusCode, invalid)
		}
	}

	provider, err := f.service.SaveWorkbenchBYOK(t.Context(), common.WorkbenchBYOKConfigInput{
		Provider: "fixture", Endpoint: "https://fixture.example/v1", Model: "fixture-model", Credential: "synthetic",
	})
	if err != nil {
		t.Fatal(err)
	}
	c := f.create("workbench", "")
	query := "?context=workbench"
	send := common.WorkbenchConversationSend{RequestID: "first", ClientID: "client", Message: "synthetic task lookup",
		AllowEgress: true, AllowTitleEgress: true, AllowTaskLookup: true, ConfigVersion: provider.ConfigVersion}
	f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 200, nil)
	f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 200, nil)
	f.waitRequest("/"+c.ID+"/requests/first"+query+"&client_id=client&revision=1", "succeeded")
	deadline := time.Now().Add(3 * time.Second)
	for {
		var detail common.WorkbenchConversationDetail
		f.call(http.MethodGet, "/"+c.ID+query, nil, 200, &detail)
		if detail.Conversation.Title == "Fixture title" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("title request did not settle")
		}
		time.Sleep(10 * time.Millisecond)
	}
	send.RequestID, send.ExpectedRevision, send.Message = "ambiguous", 1, "ambiguous"
	send.AllowTitleEgress = false
	f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 200, nil)
	f.waitRequest("/"+c.ID+"/requests/ambiguous"+query+"&client_id=client&revision=2", "failed")
	if calls.Load() != 4 {
		t.Fatalf("unexpected upstream sends: %d", calls.Load())
	}

	// Force only the reservation to fail, without altering conversation
	// admission or the transport. The provider must not be reached.
	db, err := sql.Open("sqlite3", filepath.Join(f.dir, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_usage BEFORE INSERT ON workbench_usage_model_requests
		BEGIN SELECT RAISE(ABORT, 'synthetic reservation failure'); END`); err != nil {
		t.Fatal(err)
	}
	send.RequestID, send.ExpectedRevision = "blocked", 2
	f.call(http.MethodPost, "/"+c.ID+"/requests"+query, send, 200, nil)
	f.waitRequest("/"+c.ID+"/requests/blocked"+query+"&client_id=client&revision=3", "failed")
	var blocked common.WorkbenchConversationRequest
	f.call(http.MethodGet, "/"+c.ID+"/requests/blocked"+query+"&client_id=client&revision=3", nil, 200, &blocked)
	if calls.Load() != 4 || blocked.Code != "runtime_unavailable" {
		t.Fatalf("reservation failure was not fenced: calls=%d run=%+v", calls.Load(), blocked)
	}

	read := func(view string) common.WorkbenchUsage {
		t.Helper()
		var out common.WorkbenchUsage
		path := workbenchPath + "/usage?view=" + view + window
		res, err := f.client.Get("http://apilot" + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&out) != nil {
			t.Fatalf("usage API status %d", res.StatusCode)
		}
		m := out.Totals
		if len(out.Groups) != 1 || len(out.Days) != 2 || *m.Requests != 3 || *m.DispatchUnknown != 1 ||
			m.InputTokens.Known != 1 || *m.InputTokens.Total != 10 || m.OutputTokens.Known != 2 || *m.OutputTokens.Total != 7 {
			t.Fatalf("unexpected %s usage: %+v", view, out)
		}
		snapshot, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s API: %s", view, snapshot)
		return out
	}
	if got := read("models").Groups[0]; got.Model != "fixture-model" || got.Provider != "fixture" {
		t.Fatalf("incorrect model attribution: %+v", got)
	}
	if got := read("sessions").Groups[0].ConversationID; got != c.ID {
		t.Fatalf("incorrect conversation: %s", got)
	}
	f.call(http.MethodDelete, "/"+c.ID+query, nil, 200, nil)
	f.close()
	f.open()
	if got := read("sessions").Groups[0]; got.ConversationID != "" || got.Kind != "deleted" {
		t.Fatalf("conversation deletion retained an identity: %+v", got)
	}
	read("models")
	rows, err := db.Query("SELECT purpose, dispatch, input_tokens, output_tokens, conversation_id IS NULL FROM workbench_usage_model_requests ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var purpose, dispatch string
		var input, output sql.NullInt64
		var detached bool
		if err := rows.Scan(&purpose, &dispatch, &input, &output, &detached); err != nil {
			t.Fatal(err)
		}
		if !detached {
			t.Fatal("deleted conversation still linked from event")
		}
		t.Logf("event purpose=%s dispatch=%s input=%v output=%v detached=%t", purpose, dispatch, input, output, detached)
		found++
	}
	if rows.Err() != nil || found != 4 {
		t.Fatalf("wrong stored round count %d: %v", found, rows.Err())
	}
}
